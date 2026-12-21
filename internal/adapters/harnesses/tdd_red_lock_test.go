package harnesses

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestTDDRedLockLifecycle(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "internal", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "app", "app_test.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := state.NewFileStore(t.TempDir())
	cfg := config.DefaultConfig().TDD
	h := NewTDDRedLockHarness(cfg, nil, store)
	now := time.Unix(1700000000, 0)
	h.now = func() time.Time { return now }

	prodEv := domain.Event{
		Kind:           domain.EventPreWrite,
		Mode:           domain.ModeHook,
		CWD:            repo,
		ConversationID: "conv-tdd",
		VirtualFile:    &domain.VirtualFile{Path: "internal/app/service.go", Content: "package app\n"},
	}

	// 1. No RED yet -> deny prod write.
	if got := h.Evaluate(context.Background(), prodEv); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny without RED state, got %s", got.Kind)
	}

	// 2. Writing a test file is always allowed.
	testEv := prodEv
	testEv.VirtualFile = &domain.VirtualFile{Path: "internal/app/service_test.go", Content: "package app\n"}
	if got := h.Evaluate(context.Background(), testEv); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow for test file, got %s", got.Kind)
	}

	// 3. Infra error (exit 127) or git error must NOT open RED lock.
	for _, fakeCmd := range []struct {
		cmd string
		err string
	}{
		{"git status", "exit status 1"},
		{"go test ./...", "exit status 127: command not found"},
	} {
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-tdd",
			Command: fakeCmd.cmd, ToolError: fakeCmd.err,
		})
		if got := h.Evaluate(context.Background(), prodEv); got.Kind != domain.DecisionDeny {
			t.Fatalf("expected %q (%q) NOT to unlock RED, got %s", fakeCmd.cmd, fakeCmd.err, got.Kind)
		}
	}

	// 4. Real failing test opens RED lock -> prod write allowed.
	_ = h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-tdd",
		Command: "rtk go test ./...", ToolError: "exit status 1",
	})
	if got := h.Evaluate(context.Background(), prodEv); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow after verified RED, got %s (%s)", got.Kind, got.Reason)
	}

	// 5. Passing test (GREEN) clears RED lock.
	_ = h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-tdd",
		Command: "go test ./...", ToolError: "",
	})
	if got := h.Evaluate(context.Background(), prodEv); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny after GREEN clears RED, got %s", got.Kind)
	}

	// 6. ModeCheck never blocks, and skip env bypasses hook.
	checkEv := prodEv
	checkEv.Mode = domain.ModeCheck
	if got := h.Evaluate(context.Background(), checkEv); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected ModeCheck to allow, got %s", got.Kind)
	}
	t.Setenv("SKIP_TDD_RED_LOCK", "1")
	if got := h.Evaluate(context.Background(), prodEv); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected skip env to allow, got %s", got.Kind)
	}
}

func TestTDDRedLockExemptsRepoWithoutTests(t *testing.T) {
	repo := t.TempDir()
	store := state.NewFileStore(t.TempDir())
	h := NewTDDRedLockHarness(config.DefaultConfig().TDD, nil, store)
	got := h.Evaluate(context.Background(), domain.Event{
		Kind:           domain.EventPreWrite,
		Mode:           domain.ModeHook,
		CWD:            repo,
		ConversationID: "conv-empty",
		VirtualFile:    &domain.VirtualFile{Path: "src/main.go"},
	})
	if got.Kind != domain.DecisionAllow {
		t.Fatalf("expected exploratory repo without tests to be allowed, got %s", got.Kind)
	}
}
