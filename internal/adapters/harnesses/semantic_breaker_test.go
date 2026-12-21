package harnesses

import (
	"context"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestSemanticBreakerTripsAndResetsOnDigestChange(t *testing.T) {
	repo := t.TempDir()
	store := state.NewFileStore(t.TempDir())
	digest := "digest-v1"

	h := NewSemanticBreakerHarness(domain.BreakerConfig{
		Enabled:             true,
		SimilarityThreshold: 0.80,
		MaxStagnantTurns:    3,
		Action:              "deny",
	}, store)
	h.digestFunc = func(string) string { return digest }

	// Two failed similar commands with unchanged digest.
	for _, cmd := range []string{
		"go test ./internal/adapters/harnesses -run TestFooBarBaz",
		"go test ./internal/adapters/harnesses -run TestFooBarBaz -v",
	} {
		_ = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPostCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "c-brk",
			Command: cmd, ToolError: "exit status 1",
		})
	}

	// 3rd attempt via PreToolUse should trip.
	pre := domain.Event{
		Kind: domain.EventPreCommand, Mode: domain.ModeHook, CWD: repo, ConversationID: "c-brk",
		Command: "go test ./internal/adapters/harnesses -run TestFooBarBaz -race",
	}
	if got := h.Evaluate(context.Background(), pre); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected semantic breaker deny on 3rd stagnant attempt, got %s", got.Kind)
	}

	// If git digest changes (developer/agent edited code), breaker resets.
	digest = "digest-v2"
	if got := h.Evaluate(context.Background(), pre); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow after git digest changed, got %s (%s)", got.Kind, got.Reason)
	}
}

func TestSemanticBreakerDisabledIsZeroCost(t *testing.T) {
	h := NewSemanticBreakerHarness(domain.BreakerConfig{Enabled: false}, nil)
	if h.Supports(domain.EventPreCommand) || h.Supports(domain.EventPostCommand) {
		t.Fatal("disabled semantic breaker must report Supports=false")
	}
}
