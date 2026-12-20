package harnesses

import (
	"context"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestLineBudgetLimitsAndLegacyDelta(t *testing.T) {
	h := NewLineBudgetHarness(domain.LimitsConfig{
		MaxFileLines:        10,
		MaxTSXLines:         15,
		LegacyMaxDeltaLines: 3,
		IgnorePaths:         []string{"**/vendor/**"},
	})

	// New file over limit -> deny.
	got := h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite,
		Mode: domain.ModeHook,
		VirtualFile: &domain.VirtualFile{
			Path:             "main.go",
			Exists:           false,
			ProspectiveLines: 12,
			Content:          strings.Repeat("x\n", 12),
		},
	})
	if got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny for oversized new file, got %s", got.Kind)
	}

	// Legacy file with small delta -> allow.
	got = h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite,
		Mode: domain.ModeHook,
		VirtualFile: &domain.VirtualFile{
			Path:             "legacy.go",
			Exists:           true,
			ExistingLines:    20,
			ProspectiveLines: 22,
		},
	})
	if got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow for legacy delta +2, got %s", got.Kind)
	}

	// Legacy file with delta > 3 -> deny.
	got = h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite,
		Mode: domain.ModeHook,
		VirtualFile: &domain.VirtualFile{
			Path:             "legacy.go",
			Exists:           true,
			ExistingLines:    20,
			ProspectiveLines: 25,
		},
	})
	if got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny for legacy delta +5, got %s", got.Kind)
	}

	// Ignored path -> allow.
	got = h.Evaluate(context.Background(), domain.Event{
		Kind:        domain.EventPreWrite,
		VirtualFile: &domain.VirtualFile{Path: "vendor/lib.go", ProspectiveLines: 999},
	})
	if got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow for vendor file, got %s", got.Kind)
	}
}

func TestShellSafety(t *testing.T) {
	h := NewShellSafetyHarness(domain.SafetyConfig{
		BlockNoVerify:             true,
		BlockForegroundDevServers: true,
		RequireSudoAskpass:        true,
	})

	cases := []struct {
		cmd      string
		isDaemon bool
		want     domain.DecisionKind
	}{
		{"git status", false, domain.DecisionAllow},
		{"echo 'rm -rf /'", false, domain.DecisionAllow},
		{"rm -rf /tmp/foo", false, domain.DecisionDeny},
		{"git commit --no-verify -m x", false, domain.DecisionDeny},
		{"git commit -nm x", false, domain.DecisionDeny},
		{"git -c core.hooksPath=/dev/null commit -m x", false, domain.DecisionDeny},
		{"sudo ls", false, domain.DecisionDeny},
		{"sudo -A ls", false, domain.DecisionAllow},
		{"npm run dev", false, domain.DecisionDeny},
		{"npm run dev", true, domain.DecisionAllow},
		{"docker compose up -d", false, domain.DecisionAllow},
		{"git push origin main", false, domain.DecisionForceAsk},
		{"git push --force origin feat", false, domain.DecisionForceAsk},
		{"git push --force-with-lease origin feat", false, domain.DecisionAllow},
		{"prisma migrate deploy", false, domain.DecisionForceAsk},
	}

	for _, tc := range cases {
		got := h.Evaluate(context.Background(), domain.Event{
			Kind:     domain.EventPreCommand,
			Mode:     domain.ModeHook,
			Command:  tc.cmd,
			IsDaemon: tc.isDaemon,
		})
		if got.Kind != tc.want {
			t.Errorf("cmd=%q (daemon=%v): got %s, want %s (reason=%s)", tc.cmd, tc.isDaemon, got.Kind, tc.want, got.Reason)
		}
	}
}

func TestCommandHarnessProtocol(t *testing.T) {
	h := NewCommandHarness(domain.ExternalHarnessConfig{
		Name:      "ext-deny",
		Enabled:   true,
		Events:    []string{"pre_write"},
		Command:   `printf '{"decision":"deny","reason":"blocked by ext"}'`,
		TimeoutMS: 1000,
	})
	if !h.Supports(domain.EventPreWrite) {
		t.Fatal("expected pre_write supported")
	}
	got := h.Evaluate(context.Background(), domain.Event{Kind: domain.EventPreWrite, Mode: domain.ModeHook})
	if got.Kind != domain.DecisionDeny || got.Rule != "ext-deny" {
		t.Fatalf("unexpected decision: %+v", got)
	}

	// Timeout / error degrades to warn in hook mode and deny in check mode.
	bad := NewCommandHarness(domain.ExternalHarnessConfig{
		Name:      "ext-bad",
		Enabled:   true,
		Events:    []string{"pre_write"},
		Command:   "exit 2",
		TimeoutMS: 500,
	})
	if d := bad.Evaluate(context.Background(), domain.Event{Mode: domain.ModeHook}); d.Kind != domain.DecisionWarn {
		t.Fatalf("expected warn in hook mode, got %s", d.Kind)
	}
	if d := bad.Evaluate(context.Background(), domain.Event{Mode: domain.ModeCheck}); d.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny in check mode, got %s", d.Kind)
	}
}
