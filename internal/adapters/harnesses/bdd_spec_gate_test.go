package harnesses

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestBDDSpecGate(t *testing.T) {
	repo := t.TempDir()
	cfg := config.DefaultConfig().SpecGate
	cfg.Enabled = true
	h := NewBDDSpecGateHarness(cfg, nil)

	ev := domain.Event{
		Kind:        domain.EventPreWrite,
		Mode:        domain.ModeHook,
		CWD:         repo,
		VirtualFile: &domain.VirtualFile{Path: "src/billing.go", Exists: false},
	}

	// No spec -> deny new production file.
	if got := h.Evaluate(context.Background(), ev); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny without spec, got %s", got.Kind)
	}

	// Editing an existing file is allowed even without spec.
	existing := ev
	existing.VirtualFile = &domain.VirtualFile{Path: "src/billing.go", Exists: true}
	if got := h.Evaluate(context.Background(), existing); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow for existing file, got %s", got.Kind)
	}

	// Partial spec missing Acceptance Criteria -> still deny.
	specDir := filepath.Join(repo, "docs", "specs")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specDir, "billing.md"), []byte("## Use Cases\n- Charge card\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := h.Evaluate(context.Background(), ev); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny with incomplete spec, got %s", got.Kind)
	}

	// Complete spec -> allow.
	if err := os.WriteFile(filepath.Join(specDir, "billing.md"), []byte("## Use Cases\n- Charge\n## Acceptance Criteria\n- Returns receipt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := h.Evaluate(context.Background(), ev); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow with complete spec, got %s (%s)", got.Kind, got.Reason)
	}
}
