package auth

import (
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u007/ocode/internal/config"
)

var (
	refreshMu  = map[string]*sync.Mutex{}
	refreshMuL sync.Mutex
)

func getRefreshMu(provider string) *sync.Mutex {
	refreshMuL.Lock()
	defer refreshMuL.Unlock()
	if m, ok := refreshMu[provider]; ok {
		return m
	}
	m := &sync.Mutex{}
	refreshMu[provider] = m
	return m
}

// RefreshLocked runs a provider-specific credential refresh while holding the
// per-provider refresh mutex, so concurrent refreshes for the same provider are
// serialized instead of racing. It mirrors the lock-then-re-check pattern used
// by refreshIfExpiring and additionally re-reads the stored credential after
// acquiring the lock, so a refresh already performed by another goroutine is
// reused rather than repeated.
//
// refresh performs the actual provider-specific refresh (e.g.
// GrokSubscriptionRefresh) and returns the refreshed credential. Both the re-read
// and the save go through store, the same store the caller read cred from, so a
// profile's refresh never reads or writes the base account's credential, and the
// reverse. When store holds no OAuth credential for id, cred is returned
// unrefreshed: a refresh must not bring a removed credential back. On success the
// refreshed credential is saved through store and returned. The second return
// value is always true (handled) so callers do not fall through to the generic
// refresh-token path. A failed save is logged, and the refreshed credential is
// still returned.
func RefreshLocked(id string, cred Credential, store CredentialStore, refresh func() (Credential, error)) (Credential, bool) {
	mu := getRefreshMu(id)
	mu.Lock()
	defer mu.Unlock()

	const skew = 60 * time.Second
	// Another goroutine may have finished refreshing this credential while we
	// were waiting on the lock. Re-read it from the same store and reuse the fresh
	// result instead of issuing a redundant refresh.
	current, ok := store.get(id)
	if !ok || current.Kind != KindOAuth {
		return cred, true
	}
	if current.ExpiresAt != 0 && time.Until(time.Unix(current.ExpiresAt, 0)) > skew {
		return current, true
	}
	refreshed, err := refresh()
	if err != nil || refreshed.AccessToken == "" {
		return cred, true
	}
	if serr := store.set(id, refreshed); serr != nil {
		// The rotated refresh token is not saved, so it may be lost. Log the
		// error only: it names a path, never a token.
		log.Printf("auth: save refreshed %s credential: %v", id, serr)
	}
	return refreshed, true
}

// CredentialStore is one place a credential lives: the base account's auth.json,
// or one profile's overlay in auth.profiles.json. A refresh reads the CURRENT
// value and saves its result through the same store, so a profile's rotated
// token never overwrites the base account's, and the reverse.
//
// The fields are unexported, so code outside this package can receive a
// CredentialStore (a RefreshHook does) but cannot build one of its own.
type CredentialStore struct {
	get func(id string) (Credential, bool)
	set func(id string, cred Credential) error
}

// baseCredentialStore is the base account's store.
var baseCredentialStore = CredentialStore{get: Get, set: Set}

// profileCredentialStore is one profile's store.
func profileCredentialStore(profile string) CredentialStore {
	return CredentialStore{
		get: func(id string) (Credential, bool) { return GetProfileCredential(profile, id) },
		set: func(id string, cred Credential) error { return SetProfileCredential(profile, id, cred) },
	}
}

// providerRefreshers maps a provider id to its generic refresh-token exchange.
// A test replaces an entry to stand in for the network call.
var providerRefreshers = map[string]func(refreshToken string) (Credential, error){
	"anthropic": AnthropicRefresh,
	"openai":    OpenAIRefresh,
}

// refreshIfExpiring returns a fresh credential if the stored OAuth token is
// expired or within the skew window. cred is the caller's copy, read from store.
// The refresh is saved to that same store. Falls back to the stored credential
// on refresh failure (caller decides whether to surface the error).
func refreshIfExpiring(id string, cred Credential, store CredentialStore) Credential {
	if cred.Kind != KindOAuth {
		return cred
	}
	// Provider-specific refresh (e.g. Grok's cookie-based x.com SSO refresh)
	// is delegated to a hook registered by the provider plugin, keeping the
	// shared auth layer free of per-provider special-casing. The hook gets the
	// same store, so it reads and saves in the store cred came from.
	if refreshed, handled := refreshViaHook(id, cred, store); handled {
		return refreshed
	}
	if cred.ExpiresAt == 0 || cred.RefreshToken == "" {
		return cred
	}
	const skew = 60 * time.Second
	if time.Until(time.Unix(cred.ExpiresAt, 0)) > skew {
		return cred
	}
	refresher, ok := providerRefreshers[id]
	if !ok {
		return cred
	}

	mu := getRefreshMu(id)
	mu.Lock()
	defer mu.Unlock()

	// Re-read the stored credential under the lock, through the same store. Another
	// goroutine or process may have refreshed it since the caller read it, and the
	// stored refresh token may have rotated: refreshing from the caller's copy would
	// spend a token already used. A credential that is gone is not refreshed, so
	// the refresh cannot bring a removed credential back.
	current, ok := store.get(id)
	if !ok || current.Kind != KindOAuth {
		return cred
	}
	if current.ExpiresAt == 0 || current.RefreshToken == "" ||
		time.Until(time.Unix(current.ExpiresAt, 0)) > skew {
		return current
	}

	refreshed, err := refresher(current.RefreshToken)
	if err != nil || refreshed.AccessToken == "" {
		return current
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = current.RefreshToken
	}
	refreshed.Account = current.Account
	refreshed.AccountID = current.AccountID
	if refreshed.AccountID == "" && current.AccountID != "" {
		log.Printf("warn: %s token refresh lost AccountID (was %q)", id, current.AccountID)
	}
	if serr := store.set(id, refreshed); serr != nil {
		// The refreshed token is still returned for this call, but its rotated
		// refresh token is not saved. Log the error only: it names a path.
		log.Printf("auth: save refreshed %s credential: %v", id, serr)
	}
	return refreshed
}

// Provider describes a configurable LLM provider.
type Provider struct {
	ID        string // canonical id, e.g. "openai"
	Label     string // human-readable name
	EnvVar    string // env var that holds the API key (precedence over stored key)
	OAuthFlow string // "" if not supported; otherwise a flow id ("google", "openai", "anthropic", "copilot")
}

// Providers is the registry. Order = display order in the dialog.
var Providers = []Provider{
	{ID: "openai", Label: "OpenAI", EnvVar: "OPENAI_API_KEY", OAuthFlow: "openai"},
	{ID: "anthropic", Label: "Anthropic", EnvVar: "ANTHROPIC_API_KEY", OAuthFlow: "anthropic"},
	{ID: "google", Label: "Google", EnvVar: "GOOGLE_API_KEY", OAuthFlow: "google"},
	{ID: "copilot", Label: "GitHub Copilot", EnvVar: "GITHUB_COPILOT_TOKEN", OAuthFlow: "copilot"},
	{ID: "opencode", Label: "OpenCode Zen", EnvVar: "OPENCODE_API_KEY"},
	{ID: "opencode-go", Label: "OpenCode Go", EnvVar: "OPENCODE_API_KEY"},
	{ID: "openrouter", Label: "OpenRouter", EnvVar: "OPENROUTER_API_KEY"},
	{ID: "orcarouter", Label: "OrcaRouter", EnvVar: "ORCAROUTER_API_KEY"},
	{ID: "aihubmix", Label: "AIHubMix", EnvVar: "AIHUBMIX_API_KEY"},
	{ID: "zai", Label: "Z.AI", EnvVar: "ZAI_API_KEY"},
	{ID: "zai-coding", Label: "Z.AI Coding", EnvVar: "ZAI_CODING_API_KEY"},
	{ID: "moonshot", Label: "Moonshot", EnvVar: "MOONSHOT_API_KEY"},
	{ID: "minimax", Label: "MiniMax", EnvVar: "MINIMAX_API_KEY"},
	{ID: "typesafe", Label: "TypeSafe AI (Jev, permission judge)", EnvVar: "TYPESAFE_API_KEY"},
	{ID: "alibaba", Label: "Alibaba (DashScope)", EnvVar: "DASHSCOPE_API_KEY"},
	{ID: "alibaba-coding", Label: "Alibaba Coding", EnvVar: "DASHSCOPE_CODING_API_KEY"},
	{ID: "chutes", Label: "Chutes", EnvVar: "CHUTES_API_KEY"},
	{ID: "deepseek", Label: "DeepSeek", EnvVar: "DEEPSEEK_API_KEY"},
	{ID: "grok", Label: "Grok (xAI)", EnvVar: "XAI_API_KEY"},
	{ID: "groq", Label: "Groq", EnvVar: "GROQ_API_KEY"},
	{ID: "novita-ai", Label: "Novita AI", EnvVar: "NOVITA_API_KEY"},
	{ID: "ollama-cloud", Label: "Ollama Cloud", EnvVar: "OLLAMA_API_KEY"},
	{ID: "requesty", Label: "Requesty", EnvVar: "REQUESTY_API_KEY"},
	{ID: "deepinfra", Label: "DeepInfra", EnvVar: "DEEPINFRA_API_KEY"},
	{ID: "runinfra", Label: "RunInfra", EnvVar: "RUNINFRA_GATEWAY_KEY"},
	{ID: "nvidia", Label: "NVIDIA NIM", EnvVar: "NVIDIA_API_KEY"},
	{ID: "lmstudio", Label: "LM Studio (local)"},
	{ID: "cloudflare-workers", Label: "Cloudflare Workers AI", EnvVar: "CLOUDFLARE_API_KEY"},
	{ID: "cloudflare-gateway", Label: "Cloudflare AI Gateway", EnvVar: "CLOUDFLARE_GATEWAY_KEY"},
	{ID: "codex", Label: "OpenAI Codex", EnvVar: "OPENAI_API_KEY", OAuthFlow: "openai"},
	{ID: "kakiit", Label: "kakiit LLM Gateway", EnvVar: "KAKIIT_API_KEY"},
	{ID: "meta", Label: "Meta Model API", EnvVar: "MODEL_API_KEY"},
}

// GetBaseURL returns the per-credential base URL override, or "" if none.
func GetBaseURL(id string) string {
	cred, ok := Get(id)
	if !ok {
		return ""
	}
	return cred.BaseURL
}

// GetProfileBaseURL returns the per-credential base URL override for a profile, or "" if none.
func GetProfileBaseURL(profile, id string) string {
	cred, ok := GetProfileCredential(profile, id)
	if !ok {
		return ""
	}
	return cred.BaseURL
}

// OAuthAccessToken returns the (possibly refreshed) OAuth access token for a provider.
// Returns "", false if no OAuth credential is stored.
func OAuthAccessToken(id string) (string, bool) {
	cred, ok := Get(id)
	if !ok || cred.Kind != KindOAuth {
		return "", false
	}
	cred = refreshIfExpiring(id, cred, baseCredentialStore)
	if cred.AccessToken == "" {
		return "", false
	}
	return cred.AccessToken, true
}

// OAuthAccessTokenForProfile returns the (possibly refreshed) OAuth access token for a profile/provider.
func OAuthAccessTokenForProfile(profile, id string) (string, bool) {
	cred, ok := GetProfileCredential(profile, id)
	if !ok || cred.Kind != KindOAuth {
		return "", false
	}
	cred = refreshIfExpiring(id, cred, profileCredentialStore(profile))
	if cred.AccessToken == "" {
		return "", false
	}
	return cred.AccessToken, true
}

// FindProvider returns a provider by id (or nil).
func FindProvider(id string) *Provider {
	for i := range Providers {
		if Providers[i].ID == id {
			return &Providers[i]
		}
	}
	return nil
}

// resolveKeyWithConfig returns the effective API key for a provider given a
// pre-loaded config. Precedence: OPENCODE_AUTH_TOKEN > env var > config file
// options.apiKey > stored credential > "". Accepts a pre-loaded config to avoid
// repeated disk reads when called in a loop (e.g. HydrateEnv).
func resolveKeyWithConfig(p *Provider, id string, cfg *config.Config) string {
	// 0. OPENCODE_AUTH_TOKEN env var — highest priority override.
	if v := os.Getenv("OPENCODE_AUTH_TOKEN"); v != "" {
		return v
	}
	// 0b. Active profile via OCODE_PROFILE env or window-state fallback (win-1 first).
	//     Desktop switches write window-state; this path makes the switch take effect
	//     on the next turn without requiring a process env change. v1 is window-global
	//     (all sessions see the most recent window's profile); per-window isolation
	//     requires threading windowID through session/agent construction (follow-up).
	activeProfile := activeProfileForResolution()
	if activeProfile != "" && !(ProviderEnvOutranksProfile() && p.EnvVar != "" && os.Getenv(p.EnvVar) != "") {
		if cred, ok := GetProfileCredential(activeProfile, id); ok {
			cred = refreshIfExpiring(id, cred, profileCredentialStore(activeProfile))
			if cred.Kind == KindAPIKey && cred.Key != "" {
				return cred.Key
			}
		}
		if key := providerConfigAPIKeyForProfile(cfg, activeProfile, id); key != "" {
			return key
		}
	}
	// 1. Environment variable (provider-specific env override).
	if p.EnvVar != "" {
		if v := os.Getenv(p.EnvVar); v != "" {
			return v
		}
	}
	// 2. Config file provider.<id>.options.apiKey (base config).
	if key := providerConfigAPIKey(cfg, id); key != "" {
		return key
	}
	// 3. Stored credential (auth store).
	cred, ok := Get(id)
	if ok {
		cred = refreshIfExpiring(id, cred, baseCredentialStore)
		if cred.Kind == KindAPIKey && cred.Key != "" {
			return cred.Key
		}
	}
	return ""
}

// ResolveKeyForProfile returns the effective key for provider id under the
// named profile, using the provided effective config and profile store.
func ResolveKeyForProfile(id, profile string, cfg *config.Config) string {
	p := FindProvider(id)
	if p == nil {
		return ""
	}
	if v := os.Getenv("OPENCODE_AUTH_TOKEN"); v != "" {
		return v
	}
	if profile != "" {
		if cred, ok := GetProfileCredential(profile, id); ok {
			cred = refreshIfExpiring(id, cred, profileCredentialStore(profile))
			if cred.Kind == KindAPIKey && cred.Key != "" {
				return cred.Key
			}
		}
		if key := providerConfigAPIKeyForProfile(cfg, profile, id); key != "" {
			return key
		}
	}
	return resolveKeyWithConfig(p, id, cfg)
}

func providerConfigAPIKeyForProfile(cfg *config.Config, profile, id string) string {
	if profile == "" {
		return ""
	}
	// cfg may already be the effective config (merged via EffectiveConfig), in which
	// case providerConfigAPIKey would have returned the profile value. This helper handles
	// the base-config case by reading the profile delta directly from ocodeconfig.
	return config.GetProfileProviderAPIKey(profile, id)
}

func activeProfileForResolution() string {
	if v := os.Getenv("OCODE_PROFILE"); v != "" {
		return v
	}
	// window-state fallback makes desktop window switches affect next turn.
	// Server processes only: the TUI and headless CLI have no window, and
	// window-state.json is shared with the desktop app, so reading it there
	// silently applies a stale desktop profile (and its expired keys).
	if !windowStateFallback.Load() {
		return ""
	}
	// v1 is global (win-1 preferred); per-window isolation needs windowID threading.
	if m, err := config.WindowStateForTest(); err == nil {
		if p, ok := m["win-1"]; ok && p != "" {
			return p
		}
		for _, p := range m {
			if p != "" {
				return p
			}
		}
	}
	return ""
}

var windowStateFallback atomic.Bool

// EnableWindowStateFallback lets profile resolution consult the desktop's
// window-state.json. Only the web/desktop server calls it; every other process
// (TUI, run) resolves the base config unless OCODE_PROFILE is set.
func EnableWindowStateFallback() { windowStateFallback.Store(true) }

// ProviderEnvOutranksProfile reports whether a provider env var (e.g.
// OPENCODE_API_KEY) must beat profile credentials. True everywhere except the
// server, where per-window profiles are the intended source of keys.
func ProviderEnvOutranksProfile() bool { return !windowStateFallback.Load() }

// ActiveProfile returns the currently effective profile for this process
// (OCODE_PROFILE env or window-state fallback). Exported for server wiring.
func ActiveProfile() string { return activeProfileForResolution() }

// ResolveKey returns the effective API key for a provider.
// Precedence: OPENCODE_AUTH_TOKEN > env var > config file options.apiKey > stored credential > "".
func ResolveKey(id string) string {
	p := FindProvider(id)
	if p == nil {
		return ""
	}
	cfg, _ := config.Load()
	return resolveKeyWithConfig(p, id, cfg)
}

// providerConfigAPIKey extracts provider.<id>.options.apiKey from the opencode config.
// If the value is of the form `{env:VAR}` it resolves the env var.
func providerConfigAPIKey(cfg *config.Config, id string) string {
	if cfg == nil {
		return ""
	}
	raw, ok := cfg.Provider[id]
	if !ok {
		return ""
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		return ""
	}
	opts, ok := m["options"].(map[string]interface{})
	if !ok {
		return ""
	}
	apiKeyVal, ok := opts["apiKey"]
	if !ok {
		return ""
	}
	rawKey, ok := apiKeyVal.(string)
	if !ok {
		return ""
	}
	key := ResolveEnvVarRef(rawKey)
	if key == "" {
		if envName, ok := strings.CutPrefix(rawKey, "{env:"); ok {
			envName = strings.TrimSuffix(envName, "}")
			log.Printf("warn: config provider.%s.options.apiKey references env var %s which is not set", id, envName)
		}
	}
	return key
}

// ResolveEnvVarRef resolves a value of the form {env:VAR} to the value of
// environment variable VAR. If the value doesn't match the pattern, it's
// returned as-is. If the env var is not set, an empty string is returned.
func ResolveEnvVarRef(value string) string {
	if strings.HasPrefix(value, "{env:") && strings.HasSuffix(value, "}") {
		envVar := strings.TrimSuffix(strings.TrimPrefix(value, "{env:"), "}")
		return os.Getenv(envVar)
	}
	return value
}

// HydrateEnv loads stored credentials into the process env so existing
// callers that read os.Getenv keep working. Env vars already set win.
// Precedence: existing env > config file options.apiKey > auth store.
func HydrateEnv() error {
	if err := LoadStore(); err != nil {
		return err
	}
	cfg, _ := config.Load()
	for _, p := range Providers {
		if p.EnvVar == "" {
			continue
		}
		if os.Getenv(p.EnvVar) != "" {
			continue
		}
		// Use the shared resolution order (skipping env-var step since we
		// already know it is empty above).
		if key := resolveKeyWithConfig(&p, p.ID, cfg); key != "" {
			_ = os.Setenv(p.EnvVar, key)
		}
	}
	return nil
}

// Status returns a short symbol + label describing the credential state.
func Status(id string) (symbol string, detail string) {
	p := FindProvider(id)
	if p == nil {
		return "✗", "unknown"
	}
	if p.EnvVar != "" && os.Getenv(p.EnvVar) != "" {
		return "✓", "env"
	}
	if cred, ok := Get(id); ok {
		switch cred.Kind {
		case KindAPIKey:
			return "✓", "api key"
		case KindOAuth:
			if cred.Account != "" {
				return "✓", "oauth (" + cred.Account + ")"
			}
			return "✓", "oauth"
		}
	}
	// Fall back to checking the opencode config file for options.apiKey.
	cfg, _ := config.Load()
	if key := providerConfigAPIKey(cfg, id); key != "" {
		return "✓", "config"
	}
	return "✗", "not configured"
}
