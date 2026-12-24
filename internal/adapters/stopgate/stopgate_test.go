package stopgate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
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
