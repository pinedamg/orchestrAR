package stopgate

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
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
	req := hookio.StopRequest{
		ConversationID:     payload.ConversationID,
		CWD:                payload.CWD,
		ModelName:          payload.ModelName,
		TerminationReason:  payload.TerminationReason,
		ContinuationActive: payload.ContinuationActive,
	}
	res, _, _ := EvaluateStopRequest(ctx, cfg, store, repoRoot, req, changedFiles, diffText, verifyFn)
	return antigravity.StopResponse{Decision: res.Decision, Reason: res.Reason}
}

// EvaluateStopRequest enforces the adaptive Stop lifecycle gate for any host StopRequest
// and returns the outcome, classified CheckLevel, and attempt number (1-based on continue).
func EvaluateStopRequest(
	ctx context.Context,
	cfg domain.StopConfig,
	store ports.StateStore,
	repoRoot string,
	req hookio.StopRequest,
	changedFiles []string,
	diffText string,
	verifyFn Verifier,
) (hookio.StopResult, CheckLevel, int) {
	if !cfg.Enabled || verifyFn == nil {
		return hookio.StopResult{}, LevelNone, 0
	}
	if !isNormalTermination(req.TerminationReason) {
		return hookio.StopResult{}, LevelNone, 0
	}

	level := ClassifyChanges(cfg, changedFiles, diffText)
	if level == LevelNone {
		resetRetries(store, repoRoot, req.ConversationID)
		return hookio.StopResult{}, level, 0
	}

	err := verifyFn(ctx, level, changedFiles)
	if err == nil {
		resetRetries(store, repoRoot, req.ConversationID)
		return hookio.StopResult{}, level, 0
	}

	maxRetries := cfg.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	st, loadErr := loadState(store, repoRoot, req.ConversationID)
	if loadErr != nil {
		return hookio.StopResult{}, level, 0
	}
	attempts := st.StopRetries
	if attempts >= maxRetries {
		st.StopRetries = 0
		if store != nil {
			_ = store.Save(st)
		}
		return hookio.StopResult{}, level, attempts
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
	return hookio.StopResult{Decision: "continue", Reason: reason}, level, st.StopRetries
}

func isNormalTermination(reason string) bool {
	switch reason {
	case "", "NO_TOOL_CALL", "end_turn", "completed", "stop":
		return true
	default:
		return false
	}
}

// DefaultVerify runs targeted build/test checks for LevelLight and adds checkFn for LevelMedium.
func DefaultVerify(ctx context.Context, repoRoot string, level CheckLevel, changedFiles []string, checkFn func([]string) error) error {
	modOrder, byMod := touchedGoModules(repoRoot, changedFiles)
	if len(modOrder) > 0 {
		goBin := config.FindToolBinary("go")
		if goBin == "" {
			return nil
		}
		for _, modDir := range modOrder {
			args := append([]string{"test", "-count=1"}, byMod[modDir]...)
			cmd := exec.CommandContext(ctx, goBin, args...)
			cmd.Dir = modDir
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
	}
	if level == LevelMedium && checkFn != nil {
		if err := checkFn(changedFiles); err != nil {
			return err
		}
	}
	return nil
}

func touchedGoModules(repoRoot string, changedFiles []string) ([]string, map[string][]string) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		absRoot = filepath.Clean(repoRoot)
	}
	seenMod := map[string]bool{}
	seenPkg := map[string]map[string]bool{}
	var modOrder []string
	byMod := map[string][]string{}

	for _, f := range changedFiles {
		if strings.ToLower(filepath.Ext(f)) != ".go" {
			continue
		}
		absFile := f
		if !filepath.IsAbs(absFile) {
			absFile = filepath.Join(absRoot, f)
		}
		absFile = filepath.Clean(absFile)
		fileDir := filepath.Dir(absFile)
		if info, statErr := os.Stat(fileDir); statErr != nil || !info.IsDir() || !dirHasGoFiles(fileDir) {
			continue
		}

		modDir := findGoModRoot(fileDir, absRoot)
		if modDir == "" {
			continue
		}
		rel, relErr := filepath.Rel(modDir, fileDir)
		if relErr != nil {
			continue
		}
		pkg := "."
		if rel != "." && rel != "" {
			pkg = "./" + filepath.ToSlash(rel)
		}
		if !seenMod[modDir] {
			seenMod[modDir] = true
			modOrder = append(modOrder, modDir)
			seenPkg[modDir] = map[string]bool{}
		}
		if !seenPkg[modDir][pkg] {
			seenPkg[modDir][pkg] = true
			byMod[modDir] = append(byMod[modDir], pkg)
		}
	}
	return modOrder, byMod
}

func dirHasGoFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.ToLower(filepath.Ext(e.Name())) == ".go" {
			return true
		}
	}
	return false
}

func findGoModRoot(startDir, stopRoot string) string {
	dir := filepath.Clean(startDir)
	stop := filepath.Clean(stopRoot)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		if dir == stop {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir || !strings.HasPrefix(parent, stop) {
			return ""
		}
		dir = parent
	}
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
