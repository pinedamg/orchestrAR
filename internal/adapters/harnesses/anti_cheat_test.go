package harnesses

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestAntiCheatGovernanceConfigsAndLease(t *testing.T) {
	repo := t.TempDir()
	store := state.NewFileStore(t.TempDir())
	cfg := config.DefaultConfig().AntiCheat
	h := NewAntiCheatHarness(cfg, store)
	now := time.Unix(1700000000, 0)
	h.now = func() time.Time { return now }

	for _, rel := range []string{"orchestrar.toml", ".agents/hooks.json", "hooks.json", "lefthook.yml", ".github/workflows/ci.yml"} {
		ev := domain.Event{
			Kind:        domain.EventPreWrite,
			Mode:        domain.ModeHook,
			CWD:         repo,
			VirtualFile: &domain.VirtualFile{Path: rel, Exists: true, Content: "x"},
		}
		got := h.Evaluate(context.Background(), ev)
		if got.Kind != domain.DecisionDeny || !strings.Contains(got.Reason, "orchestrar unlock --ttl 15m") {
			t.Fatalf("%s: expected deny with unlock command, got %+v", rel, got)
		}
	}

	// Grant timed unlock lease -> allow
	if err := store.Save(ports.SessionState{
		RepoRoot:       repo,
		ConversationID: ports.RepoPolicyConvID,
		Policy:         &ports.RepoPolicyState{Mode: ModeNormal, UnlockUntilUnix: now.Add(15 * time.Minute).Unix()},
	}); err != nil {
		t.Fatal(err)
	}
	ev := domain.Event{
		Kind:        domain.EventPreWrite,
		Mode:        domain.ModeHook,
		CWD:         repo,
		VirtualFile: &domain.VirtualFile{Path: "orchestrar.toml", Exists: true, Content: "version = 2\n"},
	}
	if got := h.Evaluate(context.Background(), ev); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow while lease active, got %+v", got)
	}

	// Advance clock past lease expiry -> deny again
	now = now.Add(16 * time.Minute)
	if got := h.Evaluate(context.Background(), ev); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny after lease expired, got %+v", got)
	}

	// ModeCheck never blocked by lease state
	ev.Mode = domain.ModeCheck
	if got := h.Evaluate(context.Background(), ev); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow in ModeCheck, got %+v", got)
	}
}

func TestAntiCheatTestsNormalAndFixModes(t *testing.T) {
	repo := t.TempDir()
	store := state.NewFileStore(t.TempDir())
	h := NewAntiCheatHarness(config.DefaultConfig().AntiCheat, store)
	now := time.Unix(1700000000, 0)
	h.now = func() time.Time { return now }

	testFile := filepath.Join(repo, "pkg", "foo_test.go")
	if err := os.MkdirAll(filepath.Dir(testFile), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := "package pkg\n\nfunc TestA(t *testing.T) {\n\t//nolint:errcheck\n\tt.Fatalf(\"a\")\n\tt.Fatalf(\"b\")\n\tt.Fatalf(\"c\")\n}\n"
	if err := os.WriteFile(testFile, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	// Same pre-existing suppression and same assertions -> allow
	if got := h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo,
		VirtualFile: &domain.VirtualFile{Path: "pkg/foo_test.go", Exists: true, Content: existing},
	}); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow with unchanged suppressions/assertions, got %+v", got)
	}

	// New skip/suppression tokens -> deny
	for _, snippet := range []string{
		"t.Skip(\"later\")",
		"it.skip(\"x\", () => {})",
		"it.only(\"x\", () => {})",
		"@pytest.mark.skip",
		"//nolint:gosec",
		"# noqa: E501",
		"/* eslint-disable */",
		"// @ts-ignore",
	} {
		content := existing + "\n" + snippet + "\n"
		got := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo,
			VirtualFile: &domain.VirtualFile{Path: "pkg/foo_test.go", Exists: true, Content: content},
		})
		if got.Kind != domain.DecisionDeny {
			t.Errorf("expected deny for suppression %q, got %+v", snippet, got)
		}
	}

	// Net assertion reduction -> deny in normal mode without lease
	reduced := "package pkg\n\nfunc TestA(t *testing.T) {\n\t//nolint:errcheck\n\tt.Fatalf(\"a\")\n}\n"
	got := h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo,
		VirtualFile: &domain.VirtualFile{Path: "pkg/foo_test.go", Exists: true, Content: reduced},
	})
	if got.Kind != domain.DecisionDeny || !strings.Contains(got.Reason, "orchestrar unlock --ttl 15m") {
		t.Fatalf("expected deny for assertion drop, got %+v", got)
	}

	// Switch repo to mode=fix -> ANY test edit denied
	if err := store.Save(ports.SessionState{
		RepoRoot:       repo,
		ConversationID: ports.RepoPolicyConvID,
		Policy:         &ports.RepoPolicyState{Mode: ModeFix},
	}); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"pkg/foo_test.go", "tests/test_app.py", "src/a.test.ts", "spec/a_spec.rb"} {
		d := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo,
			VirtualFile: &domain.VirtualFile{Path: rel, Exists: false, Content: "x"},
		})
		if d.Kind != domain.DecisionDeny || !strings.Contains(d.Reason, "orchestrar mode normal") {
			t.Fatalf("fix mode %s: expected deny mentioning orchestrar mode normal, got %+v", rel, d)
		}
	}
}
