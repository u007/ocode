package agent

import (
	"testing"

	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
)

// permissionDefaultCfg is a config whose small model is explicit, so the
// small-model branch never depends on the candidate search (which probes
// keyless providers through NewClient and can find one on some machines).
func permissionDefaultCfg() *config.Config {
	cfg := &config.Config{}
	cfg.Ocode.SmallModel = "prov/small-a"
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: true}
	return cfg
}

// With a TypeSafe key and no explicit judge model, the judge is Jev, labelled
// "(default)". A session clear (empty override) must land on the same default.
func TestAutoPermissionDefaultsToJevWhenTypesafeKeyPresent(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("TYPESAFE_API_KEY", "test-typesafe-key")
	want := config.DefaultJudgeModel()

	cfg := permissionDefaultCfg()
	a := newTestAgent(nil, nil, cfg, nil)

	if got := a.autoPermissionModelName(); got != want {
		t.Fatalf("judge name = %q, want %q", got, want)
	}
	if got := a.autoPermissionModelDisplayName(); got != want+" (default)" {
		t.Fatalf("judge display = %q, want %q", got, want+" (default)")
	}
	if got := DefaultPermissionModel(cfg); got != want {
		t.Fatalf("DefaultPermissionModel = %q, want %q", got, want)
	}

	a.SetAutoPermissionModel("")
	if got := a.autoPermissionModelName(); got != want {
		t.Fatalf("after session clear, judge name = %q, want %q", got, want)
	}
}

// Without a TypeSafe credential the unset judge keeps today's behaviour: the
// small model, labelled "(resolved small model)", never Jev.
func TestAutoPermissionFallsBackToSmallModelWithoutTypesafeKey(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("TYPESAFE_API_KEY", "")

	cfg := permissionDefaultCfg()
	a := newTestAgent(nil, nil, cfg, nil)

	if got := a.autoPermissionModelName(); got != "prov/small-a" {
		t.Fatalf("judge name = %q, want small model prov/small-a", got)
	}
	if got := a.autoPermissionModelDisplayName(); got != "prov/small-a (resolved small model)" {
		t.Fatalf("judge display = %q, want small-model label", got)
	}
	if got := DefaultPermissionModel(cfg); got != "prov/small-a" {
		t.Fatalf("DefaultPermissionModel = %q, want prov/small-a", got)
	}
}

// A stored /connect TypeSafe credential counts as connected, with no env var.
// The check is not cached, so a credential added after construction takes
// effect on the next call.
func TestAutoPermissionDefaultSeesStoredTypesafeCredential(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("TYPESAFE_API_KEY", "")

	cfg := permissionDefaultCfg()
	a := newTestAgent(nil, nil, cfg, nil)
	if got := a.autoPermissionModelName(); got != "prov/small-a" {
		t.Fatalf("before /connect, judge name = %q, want small model prov/small-a", got)
	}

	if err := auth.Set("typesafe", auth.Credential{Kind: auth.KindAPIKey, Key: "stored-typesafe-key"}); err != nil {
		t.Fatalf("auth.Set: %v", err)
	}
	if got := a.autoPermissionModelName(); got != config.DefaultJudgeModel() {
		t.Fatalf("after /connect, judge name = %q, want %q", got, config.DefaultJudgeModel())
	}
}

// An explicit permissions.auto.model wins over the Jev default even with a key,
// both from config and from a session override. The label has no suffix.
func TestAutoPermissionExplicitModelWinsOverJevDefault(t *testing.T) {
	setHomeTree(t, t.TempDir())
	t.Setenv("TYPESAFE_API_KEY", "test-typesafe-key")

	cfg := permissionDefaultCfg()
	cfg.Ocode.Permissions.Auto.Model = "prov/judge"
	a := newTestAgent(nil, nil, cfg, nil)

	if got := a.autoPermissionModelName(); got != "prov/judge" {
		t.Fatalf("config model: judge name = %q, want prov/judge", got)
	}
	if got := a.autoPermissionModelDisplayName(); got != "prov/judge" {
		t.Fatalf("config model: judge display = %q, want prov/judge", got)
	}

	a.SetAutoPermissionModel("prov/judge-b")
	if got := a.autoPermissionModelName(); got != "prov/judge-b" {
		t.Fatalf("session override: judge name = %q, want prov/judge-b", got)
	}
}
