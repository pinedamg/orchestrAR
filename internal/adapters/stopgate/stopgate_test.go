package stopgate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestClassifyChangesLightVsMedium(t *testing.T) {
	cfg := config.DefaultConfig().Stop

	if got := ClassifyChanges(cfg, nil, ""); got != LevelNone {
		t.Fatalf("expected LevelNone for empty changes, got %s", got)
	}
	if got := ClassifyChanges(cfg, []string{"pkg/a.go", "pkg/b.go"}, "+x := 1\n"); got != LevelLight {
		t.Fatalf("expected LevelLight for 2 normal files, got %s", got)
	}
	if got := ClassifyChanges(cfg, []string{"a.go", "b.go", "c.go", "d.go"}, ""); got != LevelMedium {
		t.Fatalf("expected LevelMedium when files > threshold, got %s", got)
	}
	if got := ClassifyChanges(cfg, []string{"pkg/a.go"}, "+import \"fmt\"\n"); got != LevelMedium {
		t.Fatalf("expected LevelMedium when diff touches import, got %s", got)
	}
	if got := ClassifyChanges(cfg, []string{"internal/core/domain/user.go"}, ""); got != LevelMedium {
		t.Fatalf("expected LevelMedium when touching domain contract path, got %s", got)
	}
	if got := ClassifyChanges(cfg, []string{"go.mod"}, ""); got != LevelMedium {
		t.Fatalf("expected LevelMedium when touching go.mod, got %s", got)
	}
}

func TestEvaluateStopRetryLifecycle(t *testing.T) {
	repo := t.TempDir()
	store := state.NewFileStore(t.TempDir())
	cfg := domain.StopConfig{Enabled: true, MaxRetries: 2, MediumThreshold: 3}
	changed := []string{"internal/app/service.go"}

	failVerify := func(_ context.Context, _ CheckLevel, _ []string) error {
		return errors.New("go test failed: FAIL TestService")
	}
	passVerify := func(_ context.Context, _ CheckLevel, _ []string) error {
		return nil
	}

	// Non-normal termination bypasses verification immediately.
	resp := EvaluateStop(context.Background(), cfg, store, repo, antigravity.StopPayload{
		ConversationID:    "conv-stop",
		TerminationReason: "USER_CANCELED",
	}, changed, "", failVerify)
	if resp.Decision != "" {
		t.Fatalf("expected allow-stop on USER_CANCELED, got %+v", resp)
	}

	// Attempt 1 -> continue (1/2)
	resp = EvaluateStop(context.Background(), cfg, store, repo, antigravity.StopPayload{
		ConversationID:    "conv-stop",
		TerminationReason: "NO_TOOL_CALL",
	}, changed, "", failVerify)
	if resp.Decision != "continue" || !strings.Contains(resp.Reason, "1/2") {
		t.Fatalf("expected continue (1/2), got %+v", resp)
	}

	// Attempt 2 -> continue (2/2)
	resp = EvaluateStop(context.Background(), cfg, store, repo, antigravity.StopPayload{
		ConversationID:     "conv-stop",
		TerminationReason:  "NO_TOOL_CALL",
		ContinuationActive: true,
	}, changed, "", failVerify)
	if resp.Decision != "continue" || !strings.Contains(resp.Reason, "2/2") {
		t.Fatalf("expected continue (2/2), got %+v", resp)
	}

	// Attempt 3 (max_retries + 1) -> stop & hand back to user, reset counter
	resp = EvaluateStop(context.Background(), cfg, store, repo, antigravity.StopPayload{
		ConversationID:     "conv-stop",
		TerminationReason:  "NO_TOOL_CALL",
		ContinuationActive: true,
	}, changed, "", failVerify)
	if resp.Decision != "" {
		t.Fatalf("expected stop after exceeding max_retries, got %+v", resp)
	}
	st, err := store.Load(repo, "conv-stop")
	if err != nil || st.StopRetries != 0 {
		t.Fatalf("expected StopRetries reset to 0 after cap, got %d (err=%v)", st.StopRetries, err)
	}

	// Passing check after a failure resets counter and allows stop.
	_ = EvaluateStop(context.Background(), cfg, store, repo, antigravity.StopPayload{
		ConversationID:    "conv-pass",
		TerminationReason: "NO_TOOL_CALL",
	}, changed, "", failVerify)
	resp = EvaluateStop(context.Background(), cfg, store, repo, antigravity.StopPayload{
		ConversationID:     "conv-pass",
		TerminationReason:  "NO_TOOL_CALL",
		ContinuationActive: true,
	}, changed, "", passVerify)
	if resp.Decision != "" {
		t.Fatalf("expected allow-stop on pass, got %+v", resp)
	}
	st, _ = store.Load(repo, "conv-pass")
	if st.StopRetries != 0 {
		t.Fatalf("expected StopRetries=0 after pass, got %d", st.StopRetries)
	}
}

func TestHasImportDiffMultilineAndNoFalsePositive(t *testing.T) {
	cfg := config.DefaultConfig().Stop
	// fmt.Println("a/b") must NOT be classified as LevelMedium import diff.
	if got := ClassifyChanges(cfg, []string{"pkg/a.go"}, "+fmt.Println(\"a/b\")\n"); got != LevelLight {
		t.Fatalf("expected LevelLight for fmt.Println(\"a/b\"), got %s", got)
	}
	// Go multi-line import lines MUST be classified as LevelMedium.
	for _, diff := range []string{
		"+\t\"github.com/example/pkg\"\n",
		"+\talias \"github.com/example/pkg\"\n",
		"+\t_ \"net/http/pprof\"\n",
	} {
		if got := ClassifyChanges(cfg, []string{"pkg/a.go"}, diff); got != LevelMedium {
			t.Fatalf("expected LevelMedium for import diff %q, got %s", diff, got)
		}
	}
}

func TestCollectGitChangesLeadingSpacePorcelain(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	run("init")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	target := filepath.Join(repo, "cmd", "orchestrar", "cmd_hook.go")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	// Modify unstaged -> porcelain emits " M cmd/orchestrar/cmd_hook.go"
	if err := os.WriteFile(target, []byte("package main\n// edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _ := CollectGitChanges(repo)
	if len(files) != 1 || files[0] != "cmd/orchestrar/cmd_hook.go" {
		t.Fatalf("expected [cmd/orchestrar/cmd_hook.go], got %v", files)
	}
}

func TestEvaluateStopRequestEndTurnAndDeletedGoFile(t *testing.T) {
	repo := t.TempDir()
	store := state.NewFileStore(t.TempDir())
	cfg := domain.StopConfig{Enabled: true, MaxRetries: 2, MediumThreshold: 3}

	called := false
	failVerify := func(_ context.Context, _ CheckLevel, _ []string) error {
		called = true
		return errors.New("boom")
	}
	res, level, attempt := EvaluateStopRequest(context.Background(), cfg, store, repo, hookio.StopRequest{
		ConversationID:    "conv-end",
		TerminationReason: "end_turn",
	}, []string{"pkg/a.go"}, "", failVerify)
	if !called || res.Decision != "continue" || level != LevelLight || attempt != 1 {
		t.Fatalf("expected end_turn to trigger continue/light/1, got res=%+v level=%s attempt=%d called=%v", res, level, attempt, called)
	}

	// Deleted .go file must be skipped by touchedGoModules.
	mods, byMod := touchedGoModules(repo, []string{"gone/deleted.go"})
	if len(mods) != 0 || len(byMod) != 0 {
		t.Fatalf("expected deleted .go file to be skipped, got mods=%v byMod=%v", mods, byMod)
	}
}
