package stopgate

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const RuleStopGate = "stop_gate"

// Verifier runs the selected adaptive verification suite and returns an error on failure.
type Verifier func(ctx context.Context, level CheckLevel, changedFiles []string) error

// EvaluateStop enforces the adaptive Stop lifecycle gate with per-session retry capping.
func EvaluateStop(
	ctx context.Context,
	cfg domain.StopConfig,
	store ports.StateStore,
	repoRoot string,
	payload antigravity.StopPayload,
	changedFiles []string,
	diffText string,
	verifyFn Verifier,
) antigravity.StopResponse {
	if !cfg.Enabled || verifyFn == nil {
		return antigravity.StopResponse{}
	}
	// Only enforce Stop verification on normal turn completion.
	if payload.TerminationReason != "" && payload.TerminationReason != "NO_TOOL_CALL" {
		return antigravity.StopResponse{}
	}

	level := ClassifyChanges(cfg, changedFiles, diffText)
	if level == LevelNone {
		resetRetries(store, repoRoot, payload.ConversationID)
		return antigravity.StopResponse{}
	}

	err := verifyFn(ctx, level, changedFiles)
	if err == nil {
		resetRetries(store, repoRoot, payload.ConversationID)
		return antigravity.StopResponse{}
	}

	maxRetries := cfg.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	st, loadErr := loadState(store, repoRoot, payload.ConversationID)
	if loadErr != nil {
		return antigravity.StopResponse{}
	}
	attempts := st.StopRetries
	if attempts >= maxRetries {
		// Hand control back to user and reset counter to prevent infinite loops.
		st.StopRetries = 0
		if store != nil {
			_ = store.Save(st)
		}
		return antigravity.StopResponse{}
	}

	st.StopRetries = attempts + 1
	if store != nil {
		_ = store.Save(st)
	}
	reason := domain.FormatRemediation(
		RuleStopGate,
		fmt.Sprintf("%s verification failed before stop (attempt %d/%d): %s", level, st.StopRetries, maxRetries, strings.TrimSpace(err.Error())),
		"fix the reported build/test/check failures and verify before concluding",
	)
	return antigravity.StopResponse{Decision: "continue", Reason: reason}
}

// DefaultVerify runs targeted build/test checks for LevelLight and adds checkFn for LevelMedium.
func DefaultVerify(ctx context.Context, repoRoot string, level CheckLevel, changedFiles []string, checkFn func([]string) error) error {
	goPkgs := touchedGoPackages(changedFiles)
	if len(goPkgs) > 0 {
		goBin := config.FindToolBinary("go")
		if goBin == "" {
			return nil
		}
		args := append([]string{"test", "-count=1"}, goPkgs...)
		cmd := exec.CommandContext(ctx, goBin, args...)
		cmd.Dir = repoRoot
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(out.String())
			if msg == "" {
				msg = err.Error()
			}
			return fmt.Errorf("go test failed:\n%s", msg)
		}
	}
	if level == LevelMedium && checkFn != nil {
		if err := checkFn(changedFiles); err != nil {
			return err
		}
	}
	return nil
}

func touchedGoPackages(changedFiles []string) []string {
	seen := map[string]bool{}
	var pkgs []string
	for _, f := range changedFiles {
		if strings.ToLower(filepath.Ext(f)) != ".go" {
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(f))
		if dir == "." || dir == "" {
			dir = "."
		} else if !strings.HasPrefix(dir, "./") {
			dir = "./" + dir
		}
		if !seen[dir] {
			seen[dir] = true
			pkgs = append(pkgs, dir)
		}
	}
	return pkgs
}

func loadState(store ports.StateStore, repoRoot, convID string) (ports.SessionState, error) {
	if store == nil {
		return ports.SessionState{RepoRoot: repoRoot, ConversationID: convID}, nil
	}
	return store.Load(repoRoot, convID)
}

func resetRetries(store ports.StateStore, repoRoot, convID string) {
	if store == nil {
		return
	}
	st, err := store.Load(repoRoot, convID)
	if err != nil || st.StopRetries == 0 {
		return
	}
	st.StopRetries = 0
	_ = store.Save(st)
}
