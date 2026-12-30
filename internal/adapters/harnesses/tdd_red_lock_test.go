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

func TestTDDRedLockMatchesBinaryPaths(t *testing.T) {
	h := NewTDDRedLockHarness(config.DefaultConfig().TDD, nil, nil)
	cases := []struct {
		cmd  string
		want bool
	}{
		{"/home/user/.local/go/bin/go test ./...", true},
		{"GOCACHE=/tmp/gocache /home/user/.local/go/bin/go test -count=1 ./...", true},
		{".venv/bin/pytest tests/unit", true},
		{"./node_modules/.bin/vitest run", true},
		{"bin/rspec spec/models", true},
		{"/usr/bin/git status", false},
		{"go test ./... && false", false},
		{"/usr/local/bin/rtk go test ./...", true},
	}
	for _, tc := range cases {
		if got := h.matchesTestCommand(tc.cmd); got != tc.want {
			t.Errorf("matchesTestCommand(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}
}

func TestTDDRedLockTranscriptOutcome(t *testing.T) {
	setupRepo := func(t *testing.T) (string, *TDDRedLockHarness, string) {
		t.Helper()
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, "internal", "app"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "internal", "app", "app_test.go"), []byte("package app\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		store := state.NewFileStore(t.TempDir())
		h := NewTDDRedLockHarness(config.DefaultConfig().TDD, nil, store)
		tp := filepath.Join(t.TempDir(), "transcript.jsonl")
		return repo, h, tp
	}

	// Case A: immediate transcript flush with exit_code: 1 and ToolError: ""
	t.Run("immediate transcript failure unlocks RED", func(t *testing.T) {
		repo, h, tp := setupRepo(t)
		line := `{"step_index":42,"status":"DONE","exit_code":1,"content":"Command exited with code 1.\nFAIL"}` + "\n"
		if err := os.WriteFile(tp, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-a",
			StepIdx: 42, TranscriptPath: tp, Command: "/home/u/.local/go/bin/go test ./...", ToolError: "",
		})
		got := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-a",
			TranscriptPath: tp, VirtualFile: &domain.VirtualFile{Path: "internal/app/service.go"},
		})
		if got.Kind != domain.DecisionAllow {
			t.Fatalf("expected allow from immediate transcript exit_code=1, got %s (%s)", got.Kind, got.Reason)
		}
	})

	// Case B: deferred transcript flush -> PostToolUse runs before step line flushed, resolved on PreWrite
	t.Run("deferred transcript failure resolves on PreWrite", func(t *testing.T) {
		repo, h, tp := setupRepo(t)
		_ = os.WriteFile(tp, []byte(`{"step_index":40,"status":"DONE","exit_code":0}`+"\n"), 0o644)
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-b",
			StepIdx: 43, TranscriptPath: tp, Command: "go test ./...", ToolError: "",
		})
		line43 := `{"step_index":43,"status":"DONE","exit_code":1,"content":"FAIL"}` + "\n"
		f, err := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(line43)
		_ = f.Close()

		got := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-b",
			TranscriptPath: tp, VirtualFile: &domain.VirtualFile{Path: "internal/app/service.go"},
		})
		if got.Kind != domain.DecisionAllow {
			t.Fatalf("expected deferred transcript exit_code=1 to allow, got %s (%s)", got.Kind, got.Reason)
		}
	})

	// Case C: deferred GREEN clears prior RED lock
	t.Run("deferred transcript pass clears RED", func(t *testing.T) {
		repo, h, tp := setupRepo(t)
		_ = os.WriteFile(tp, []byte(`{"step_index":41,"status":"DONE","exit_code":1,"content":"FAIL"}`+"\n"), 0o644)
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-c",
			StepIdx: 41, TranscriptPath: tp, Command: "go test ./...", ToolError: "",
		})
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-c",
			StepIdx: 44, TranscriptPath: tp, Command: "go test ./...", ToolError: "",
		})
		f, err := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(`{"step_index":44,"status":"DONE","exit_code":0,"content":"ok"}` + "\n")
		_ = f.Close()

		got := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-c",
			TranscriptPath: tp, VirtualFile: &domain.VirtualFile{Path: "internal/app/service.go"},
		})
		if got.Kind != domain.DecisionDeny {
			t.Fatalf("expected deferred exit_code=0 to clear RED and deny, got %s", got.Kind)
		}
	})

	// Case D: transcript infra error 127 / command not found does NOT unlock RED
	t.Run("transcript infra error does not unlock RED", func(t *testing.T) {
		repo, h, tp := setupRepo(t)
		line := `{"step_index":45,"status":"DONE","exit_code":127,"content":"bash: go: command not found"}` + "\n"
		if err := os.WriteFile(tp, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-d",
			StepIdx: 45, TranscriptPath: tp, Command: "go test ./...", ToolError: "",
		})
		got := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-d",
			TranscriptPath: tp, VirtualFile: &domain.VirtualFile{Path: "internal/app/service.go"},
		})
		if got.Kind != domain.DecisionDeny {
			t.Fatalf("expected infra error 127 NOT to unlock RED, got %s", got.Kind)
		}
	})

	// Case E: StepIdx==0 GREEN clears active RED lock even when TranscriptPath is set (Claude/Codex).
	t.Run("step zero GREEN clears RED lock", func(t *testing.T) {
		repo, h, tp := setupRepo(t)
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-e",
			TranscriptPath: tp, Command: "go test ./...", ToolError: "exit status 1",
		})
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-e",
			StepIdx: 0, TranscriptPath: tp, Command: "go test ./...", ToolError: "",
		})
		got := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-e",
			TranscriptPath: tp, VirtualFile: &domain.VirtualFile{Path: "internal/app/service.go"},
		})
		if got.Kind != domain.DecisionDeny {
			t.Fatalf("expected StepIdx==0 GREEN to clear RED lock, got %s", got.Kind)
		}
	})

	// Case F: exit_code=1 with "no such file or directory" in content is real test failure, NOT infra error.
	t.Run("exit_code 1 with no such file or directory unlocks RED", func(t *testing.T) {
		repo, h, tp := setupRepo(t)
		line := `{"step_index":50,"status":"DONE","exit_code":1,"content":"FAIL: open foo.txt: no such file or directory"}` + "\n"
		if err := os.WriteFile(tp, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-f",
			StepIdx: 50, TranscriptPath: tp, Command: "go test ./...", ToolError: "",
		})
		got := h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite, Mode: domain.ModeHook, CWD: repo, ConversationID: "conv-f",
			TranscriptPath: tp, VirtualFile: &domain.VirtualFile{Path: "internal/app/service.go"},
		})
		if got.Kind != domain.DecisionAllow {
			t.Fatalf("expected exit_code=1 with 'no such file or directory' to unlock RED, got %s", got.Kind)
		}
	})
}
