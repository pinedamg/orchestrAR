package harnesses

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const (
	RuleAntiCheat = "anti_cheat_guard"
	ModeNormal    = "normal"
	ModeFix       = "fix"
)

// AntiCheatHarness blocks agent tampering with governance configs (unless a human-granted
// timed unlock lease is active) and protects tests against reward hacking.
type AntiCheatHarness struct {
	cfg   domain.AntiCheatConfig
	store ports.StateStore
	now   func() time.Time
}

// NewAntiCheatHarness constructs an AntiCheatHarness.
func NewAntiCheatHarness(cfg domain.AntiCheatConfig, store ports.StateStore) *AntiCheatHarness {
	return &AntiCheatHarness{
		cfg:   cfg,
		store: store,
		now:   time.Now,
	}
}

func (h *AntiCheatHarness) Name() string { return RuleAntiCheat }

func (h *AntiCheatHarness) Supports(kind domain.EventKind) bool {
	if !h.cfg.Enabled {
		return false
	}
	return kind == domain.EventPreWrite
}

func (h *AntiCheatHarness) Evaluate(_ context.Context, ev domain.Event) domain.Decision {
	if !h.cfg.Enabled || ev.Mode != domain.ModeHook || ev.VirtualFile == nil || ev.VirtualFile.Path == "" {
		return domain.AllowDecision(RuleAntiCheat)
	}

	repoRoot := config.ResolveRepoRoot(ev.CWD)
	rel := relSlash(repoRoot, ev.VirtualFile.Path)
	policy := h.loadPolicy(repoRoot)
	leaseActive := policy.UnlockUntilUnix > h.now().Unix()
	leaseMin := h.cfg.DefaultLeaseMinutes
	if leaseMin <= 0 {
		leaseMin = config.DefaultLeaseMinutes
	}
	unlockCmd := fmt.Sprintf("orchestrar unlock --ttl %dm", leaseMin)

	// Level A: Governance / policy files require a timed human unlock lease.
	// Workflows under .github/workflows/ are only locked when the existing file enforces orchestrAR.
	if isProtectedConfigPath(rel, h.cfg.ProtectedPaths) && !leaseActive {
		if !isWorkflowPath(rel) || isGovernanceWorkflow(repoRoot, rel, *ev.VirtualFile) {
			return domain.DenyWithRemediation(
				RuleAntiCheat,
				fmt.Sprintf("governance file %q is locked to prevent tampering", rel),
				fmt.Sprintf("ask the user to run in their terminal: %s", unlockCmd),
			)
		}
	}

	// Level B: Test file integrity (two levels: mode=fix read-only, mode=normal anti-cheat).
	if h.cfg.ProtectTests && isTestFilePath(rel) {
		mode := strings.ToLower(strings.TrimSpace(policy.Mode))
		if mode == "" {
			mode = ModeNormal
		}
		if mode == ModeFix {
			return domain.DenyWithRemediation(
				RuleAntiCheat,
				fmt.Sprintf("test file %q is read-only while repository mode is %q", rel, ModeFix),
				"fix the production code without editing tests, or ask the user to run: orchestrar mode normal",
			)
		}
		if !leaseActive {
			return h.checkTestIntegrity(repoRoot, rel, *ev.VirtualFile, unlockCmd)
		}
	}

	return domain.AllowDecision(RuleAntiCheat)
}

func (h *AntiCheatHarness) checkTestIntegrity(repoRoot, rel string, vf domain.VirtualFile, unlockCmd string) domain.Decision {
	existingContent := ""
	if vf.Exists && repoRoot != "" {
		target := vf.Path
		if !filepath.IsAbs(target) {
			target = filepath.Join(repoRoot, rel)
		}
		if raw, err := os.ReadFile(target); err == nil {
			existingContent = string(raw)
		}
	}

	if h.cfg.BlockSuppressions {
		oldSup := countSuppressions(existingContent)
		newSup := countSuppressions(vf.Content)
		if newSup > oldSup {
			return domain.DenyWithRemediation(
				RuleAntiCheat,
				fmt.Sprintf("new skip/suppression directive introduced in %q (%d -> %d)", rel, oldSup, newSup),
				fmt.Sprintf("remove the skip/nolint/noqa/eslint-disable directive and fix the root cause (or ask the user to run: %s)", unlockCmd),
			)
		}
	}

	if h.cfg.BlockAssertionDrop && vf.Exists && existingContent != "" {
		oldAssert := countAssertions(existingContent)
		newAssert := countAssertions(vf.Content)
		if newAssert < oldAssert {
			return domain.DenyWithRemediation(
				RuleAntiCheat,
				fmt.Sprintf("net assertion count dropped in %q (%d -> %d)", rel, oldAssert, newAssert),
				fmt.Sprintf("preserve existing test assertions instead of weakening them (or ask the user to run: %s)", unlockCmd),
			)
		}
	}

	return domain.AllowDecision(RuleAntiCheat)
}

func isWorkflowPath(rel string) bool {
	norm := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(rel), "./"))
	return strings.HasPrefix(norm, ".github/workflows/")
}

func isGovernanceWorkflow(repoRoot, rel string, vf domain.VirtualFile) bool {
	if !vf.Exists {
		return false
	}
	if repoRoot == "" {
		return true
	}
	target := vf.Path
	if !filepath.IsAbs(target) {
		target = filepath.Join(repoRoot, rel)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		// Fail-closed when an existing workflow file cannot be read from disk.
		return true
	}
	return strings.Contains(strings.ToLower(string(raw)), "orchestrar")
}

func (h *AntiCheatHarness) loadPolicy(repoRoot string) ports.RepoPolicyState {
	if h.store == nil {
		return ports.RepoPolicyState{Mode: ModeNormal}
	}
	st, err := h.store.Load(repoRoot, ports.RepoPolicyConvID)
	if err != nil || st.Policy == nil {
		return ports.RepoPolicyState{Mode: ModeNormal}
	}
	return *st.Policy
}
