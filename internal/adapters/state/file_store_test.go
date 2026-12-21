package state

import (
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestFileStoreRoundTripAndIsolation(t *testing.T) {
	store := NewFileStore(t.TempDir())
	repoA := t.TempDir()
	repoB := t.TempDir()

	// Missing state returns initialized zero state without error.
	st, err := store.Load(repoA, "conv-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if st.TDD != nil || st.Breaker != nil {
		t.Fatalf("expected clean state, got %+v", st)
	}

	st.TDD = &ports.TDDState{RedAtUnix: 1700000000, Command: "go test ./...", Error: "exit status 1"}
	st.Breaker = &ports.BreakerState{StagnantCount: 2, LastDigest: "abc123", RecentActions: []string{"go test"}}
	if err := store.Save(st); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	loaded, err := store.Load(repoA, "conv-1")
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if loaded.TDD == nil || loaded.TDD.Command != "go test ./..." {
		t.Fatalf("unexpected TDD state: %+v", loaded.TDD)
	}
	if loaded.Breaker == nil || loaded.Breaker.StagnantCount != 2 {
		t.Fatalf("unexpected Breaker state: %+v", loaded.Breaker)
	}

	listA, err := store.ListByRepo(repoA)
	if err != nil || len(listA) != 1 {
		t.Fatalf("expected 1 state in repoA, got len=%d err=%v", len(listA), err)
	}
	listB, err := store.ListByRepo(repoB)
	if err != nil || len(listB) != 0 {
		t.Fatalf("expected 0 states in repoB, got len=%d err=%v", len(listB), err)
	}
}
