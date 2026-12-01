package agent

import (
	"encoding/json"
	"fmt"

	"github.com/u007/ocode/internal/pricing"
)

type TokenUsage struct {
	PromptTokens     *int64 `json:"prompt_tokens,omitempty"`
	CompletionTokens *int64 `json:"completion_tokens,omitempty"`
	TotalTokens      *int64 `json:"total_tokens,omitempty"`
	CacheReadTokens  *int64 `json:"cache_read_tokens,omitempty"`
	// PromptIncludesCacheRead marks providers whose prompt/input token count
	// already includes cache-read tokens (e.g. OpenAI/DeepSeek-style usage
	// payloads). Anthropic-style payloads keep this false because their input
	// tokens exclude cache reads.
	PromptIncludesCacheRead bool `json:"-"`
	// CacheWriteTokens counts tokens written to the prompt cache (Anthropic's
	// cache_creation_input_tokens), billed at the model's cache_write rate.
	CacheWriteTokens *int64 `json:"cache_write_tokens,omitempty"`
	// ContextOccupancy is the provider-reported number of tokens occupying the
	// context window at the end of a call. Anthropic-style usage keeps cache
	// reads and writes outside input_tokens, so input_tokens alone undercounts
	// occupancy. Nil when the provider gives no usable full-prompt count.
	// Not serialized: spend keeps billing PromptTokens separately.
	ContextOccupancy *int64 `json:"-"`
	// ContextWindow is the provider-reported context-window size for the model
	// that produced this response. Only the Claude Code transport currently
	// reports one (result.modelUsage[model].contextWindow).
	ContextWindow *int64 `json:"-"`
}

func parseOpenAIUsage(raw json.RawMessage) (*TokenUsage, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	var payload struct {
		PromptTokens         *int64 `json:"prompt_tokens"`
		CompletionTokens     *int64 `json:"completion_tokens"`
		TotalTokens          *int64 `json:"total_tokens"`
		PromptCacheHitTokens *int64 `json:"prompt_cache_hit_tokens"`
		PromptTokensDetails  *struct {
			CachedTokens *int64 `json:"cached_tokens"`
			// CreatedCacheTokens counts input tokens that CREATED (warmed) a
			// prefix-cache entry on this request — runinfra reports it beside
			// cached_tokens. Like cached_tokens it is a subset of
			// prompt_tokens (already billed at the plain input rate), so it is
			// surfaced as CacheWriteTokens for visibility only;
			// SpendWithPricing never adds a cache-write charge for
			// OpenAI-style payloads.
			CreatedCacheTokens *int64 `json:"created_cache_tokens"`
		} `json:"prompt_tokens_details"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}

	var cacheRead *int64
	if payload.PromptTokensDetails != nil && payload.PromptTokensDetails.CachedTokens != nil {
		cacheRead = payload.PromptTokensDetails.CachedTokens
	} else if payload.PromptCacheHitTokens != nil {
		cacheRead = payload.PromptCacheHitTokens
	}

	var cacheWrite *int64
	if payload.PromptTokensDetails != nil {
		cacheWrite = payload.PromptTokensDetails.CreatedCacheTokens
	}

	return &TokenUsage{
		PromptTokens:            payload.PromptTokens,
		CompletionTokens:        payload.CompletionTokens,
		TotalTokens:             payload.TotalTokens,
		CacheReadTokens:         cacheRead,
		CacheWriteTokens:        cacheWrite,
		PromptIncludesCacheRead: true,
	}, nil
}

func parseAnthropicUsage(raw json.RawMessage) (*TokenUsage, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	var payload struct {
		InputTokens              *int64 `json:"input_tokens"`
		OutputTokens             *int64 `json:"output_tokens"`
		CacheReadInputTokens     *int64 `json:"cache_read_input_tokens"`
		CacheCreationInputTokens *int64 `json:"cache_creation_input_tokens"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}

	usage := &TokenUsage{
		PromptTokens:            payload.InputTokens,
		CompletionTokens:        payload.OutputTokens,
		CacheReadTokens:         payload.CacheReadInputTokens,
		PromptIncludesCacheRead: false,
		CacheWriteTokens:        payload.CacheCreationInputTokens,
	}
	if occupancy := anthropicContextOccupancy(usage); occupancy > 0 {
		usage.ContextOccupancy = &occupancy
	}
	return usage, nil
}

// anthropicContextOccupancy sums the three mutually exclusive parts of an
// Anthropic prompt: uncached input, cache reads and cache writes. Callers must
// use the LAST message's usage, not a turn-total that sums repeated reads of
// the same cached prefix across tool-loop iterations.
func anthropicContextOccupancy(u *TokenUsage) int64 {
	if u == nil || u.PromptTokens == nil {
		return 0
	}
	total := *u.PromptTokens
	if u.CacheReadTokens != nil {
		total += *u.CacheReadTokens
	}
	if u.CacheWriteTokens != nil {
		total += *u.CacheWriteTokens
	}
	return total
}

// parseOpenAIResponsesUsage parses usage from the OpenAI Responses API,
// which uses input_tokens/output_tokens instead of prompt_tokens/completion_tokens.
// Zen gateways in front of non-OpenAI upstreams (e.g. Muse Spark via Console)
// may forward Anthropic-shaped cache fields on the same object, so accept
// those aliases too. OpenAI-shape hits keep PromptIncludesCacheRead=true;
// Anthropic-flat-shape hits keep it false (input_tokens excludes cache reads).
func parseOpenAIResponsesUsage(raw json.RawMessage) (*TokenUsage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var payload struct {
		InputTokens          *int64 `json:"input_tokens"`
		OutputTokens         *int64 `json:"output_tokens"`
		TotalTokens          *int64 `json:"total_tokens"`
		PromptCacheHitTokens *int64 `json:"prompt_cache_hit_tokens"`
		PromptTokensDetails  *struct {
			CachedTokens *int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		InputTokensDetails *struct {
			CachedTokens *int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		CacheReadInputTokens     *int64 `json:"cache_read_input_tokens"`
		CacheCreationInputTokens *int64 `json:"cache_creation_input_tokens"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.InputTokens == nil && payload.OutputTokens == nil && payload.TotalTokens == nil &&
		payload.CacheReadInputTokens == nil && payload.CacheCreationInputTokens == nil {
		return nil, nil
	}
	var cacheRead *int64
	switch {
	case payload.PromptTokensDetails != nil && payload.PromptTokensDetails.CachedTokens != nil:
		cacheRead = payload.PromptTokensDetails.CachedTokens
	case payload.InputTokensDetails != nil && payload.InputTokensDetails.CachedTokens != nil:
		cacheRead = payload.InputTokensDetails.CachedTokens
	case payload.PromptCacheHitTokens != nil:
		cacheRead = payload.PromptCacheHitTokens
	case payload.CacheReadInputTokens != nil:
		cacheRead = payload.CacheReadInputTokens
	}
	var cacheWrite *int64
	if payload.CacheCreationInputTokens != nil {
		cacheWrite = payload.CacheCreationInputTokens
	}
	// OpenAI-shape cache counters (cached_tokens subsets of input_tokens)
	// dominate when both shapes are present: input_tokens already includes
	// the hit, so PromptIncludesCacheRead stays true. Only a purely flat
	// Anthropic shape (no OpenAI-shape counter) means input_tokens excludes
	// cache reads.
	hasOpenAICache := (payload.PromptTokensDetails != nil && payload.PromptTokensDetails.CachedTokens != nil) ||
		(payload.InputTokensDetails != nil && payload.InputTokensDetails.CachedTokens != nil) ||
		payload.PromptCacheHitTokens != nil
	includesCacheRead := true
	if !hasOpenAICache && (payload.CacheReadInputTokens != nil || payload.CacheCreationInputTokens != nil) {
		includesCacheRead = false
	}
	return &TokenUsage{
		PromptTokens:            payload.InputTokens,
		CompletionTokens:        payload.OutputTokens,
		TotalTokens:             payload.TotalTokens,
		CacheReadTokens:         cacheRead,
		CacheWriteTokens:        cacheWrite,
		PromptIncludesCacheRead: includesCacheRead,
	}, nil
}

func usageForProvider(provider string, raw json.RawMessage) (*TokenUsage, error) {
	switch provider {
	case "anthropic":
		return parseAnthropicUsage(raw)
	default:
		var probe struct {
			InputTokens              *int64 `json:"input_tokens"`
			OutputTokens             *int64 `json:"output_tokens"`
			CacheReadInputTokens     *int64 `json:"cache_read_input_tokens"`
			CacheCreationInputTokens *int64 `json:"cache_creation_input_tokens"`
		}
		if err := json.Unmarshal(raw, &probe); err == nil {
			if probe.InputTokens != nil || probe.OutputTokens != nil || probe.CacheReadInputTokens != nil || probe.CacheCreationInputTokens != nil {
				return parseAnthropicUsage(raw)
			}
		}
		return parseOpenAIUsage(raw)
	}
}

// NormalizedPromptTokens returns prompt/input tokens with cache-read tokens
// excluded, regardless of whether the provider's raw usage payload already
// folds cache reads into the prompt count (OpenAI/DeepSeek/opencode-go-style)
// or keeps them separate (Anthropic-style). This gives callers a single,
// provider-independent denominator for cache-hit-ratio calculations.
func (u *TokenUsage) NormalizedPromptTokens() int64 {
	if u == nil || u.PromptTokens == nil {
		return 0
	}
	prompt := *u.PromptTokens
	if !u.PromptIncludesCacheRead || u.CacheReadTokens == nil {
		return prompt
	}
	cacheRead := *u.CacheReadTokens
	if prompt > cacheRead {
		return prompt - cacheRead
	}
	return 0
}

func (u *TokenUsage) Spend(model string) *float64 {
	if u == nil {
		return nil
	}

	modelPricing, ok := pricing.Lookup(model)
	if !ok {
		return nil
	}

	return u.SpendWithPricing(modelPricing)
}

// DebugLog appends a TOKENS debug-log entry through emit, which callers pass
// as the owning client's emitDebug so the entry is attributed to that client's
// session. A nil emit falls back to the process-global sink. Passing the
// emitter (rather than calling the package-level emitDebug here) is what keeps
// per-session token usage out of every other session's Logs tab.
func (u *TokenUsage) DebugLog(model string, emit func(kind, msg string)) {
	if u == nil {
		return
	}
	if emit == nil {
		emit = emitDebug
	}
	prompt := int64(0)
	if u.PromptTokens != nil {
		prompt = *u.PromptTokens
	}
	completion := int64(0)
	if u.CompletionTokens != nil {
		completion = *u.CompletionTokens
	}
	cacheRead := int64(0)
	if u.CacheReadTokens != nil {
		cacheRead = *u.CacheReadTokens
	}
	cacheWrite := int64(0)
	if u.CacheWriteTokens != nil {
		cacheWrite = *u.CacheWriteTokens
	}
	emit("TOKENS", fmt.Sprintf("model=%s input=%d cache_read=%d cache_write=%d output=%d",
		model, prompt, cacheRead, cacheWrite, completion))
}

func (u *TokenUsage) SpendWithPricing(modelPricing pricing.ModelPricing) *float64 {
	if u == nil || u.PromptTokens == nil || u.CompletionTokens == nil {
		return nil
	}

	// PromptTokens semantics vary by provider:
	// - OpenAI/DeepSeek-style payloads include cache-read tokens inside prompt
	//   tokens and expose the cache hit count separately.
	// - Anthropic-style payloads keep cache reads out of input_tokens.
	// Bill cached tokens exactly once by subtracting them from prompt tokens when
	// they are already included, otherwise add them at the dedicated cache-read
	// rate.
	promptTokens := float64(*u.PromptTokens)
	cacheReadTokens := float64(0)
	if u.CacheReadTokens != nil {
		cacheReadTokens = float64(*u.CacheReadTokens)
	}
	if u.PromptIncludesCacheRead && cacheReadTokens > 0 && modelPricing.CacheReadPerMillion > 0 {
		if promptTokens > cacheReadTokens {
			promptTokens -= cacheReadTokens
		} else {
			promptTokens = 0
		}
	}

	spend := (promptTokens * modelPricing.InputPerMillion / 1_000_000) +
		(float64(*u.CompletionTokens) * modelPricing.OutputPerMillion / 1_000_000)
	if cacheReadTokens > 0 && modelPricing.CacheReadPerMillion > 0 {
		spend += cacheReadTokens * modelPricing.CacheReadPerMillion / 1_000_000
	}
	// Cache-write tokens from OpenAI-style payloads (e.g. runinfra's
	// created_cache_tokens) are a subset of prompt_tokens and were already
	// billed at the plain input rate above — adding a cache-write charge here
	// would double-count them. Only Anthropic-style payloads, whose cache
	// creation tokens sit outside input_tokens, get a cache-write charge.
	if u.CacheWriteTokens != nil && modelPricing.CacheWritePerMillion > 0 && !u.PromptIncludesCacheRead {
		spend += float64(*u.CacheWriteTokens) * modelPricing.CacheWritePerMillion / 1_000_000
	}
	return &spend
}
