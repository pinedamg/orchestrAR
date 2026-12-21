package harnesses

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const RuleTDDRedLock = "tdd_red_lock"

var shellInfraErrorMarkers = []string{
	"exit status 127",
	"exit status 126",
	"command not found",
	"executable file not found",
	"no such file or directory",
}

// TDDRedLockHarness enforces a verified failing test (RED) before writing production code.
// It only runs in ModeHook (never blocking offline ModeCheck / CI).
type TDDRedLockHarness struct {
	cfg           domain.TDDConfig
	ignorePaths   []string
	store         ports.StateStore
	extraPatterns []string
	now           func() time.Time
}

// NewTDDRedLockHarness constructs a TDDRedLockHarness.
func NewTDDRedLockHarness(cfg domain.TDDConfig, ignorePaths []string, store ports.StateStore, extraCmds ...[]string) *TDDRedLockHarness {
	var extra []string
	for _, cmd := range extraCmds {
		if len(cmd) > 0 {
			extra = append(extra, strings.Join(cmd, " "))
		}
	}
	return &TDDRedLockHarness{
		cfg:           cfg,
		ignorePaths:   ignorePaths,
		store:         store,
		extraPatterns: extra,
		now:           time.Now,
	}
}

func (h *TDDRedLockHarness) Name() string { return RuleTDDRedLock }

func (h *TDDRedLockHarness) Supports(kind domain.EventKind) bool {
	if h.cfg.Mode != "red-lock" {
		return false
	}
	return kind == domain.EventPreWrite || kind == domain.EventPostCommand
}

func (h *TDDRedLockHarness) Evaluate(_ context.Context, ev domain.Event) domain.Decision {
	if ev.Mode != domain.ModeHook || h.cfg.Mode != "red-lock" || h.store == nil {
		return domain.AllowDecision(RuleTDDRedLock)
	}

	repoRoot := config.ResolveRepoRoot(ev.CWD)
	switch ev.Kind {
	case domain.EventPostCommand:
		return h.handlePostCommand(repoRoot, ev)
	case domain.EventPreWrite:
		return h.handlePreWrite(repoRoot, ev)
	default:
		return domain.AllowDecision(RuleTDDRedLock)
	}
}

func (h *TDDRedLockHarness) handlePostCommand(repoRoot string, ev domain.Event) domain.Decision {
	if !h.matchesTestCommand(ev.Command) {
		return domain.AllowDecision(RuleTDDRedLock)
	}
	if isShellInfraError(ev.ToolError) {
		return domain.AllowDecision(RuleTDDRedLock)
	}

	st, err := h.store.Load(repoRoot, ev.ConversationID)
	if err != nil {
		return domain.AllowDecision(RuleTDDRedLock)
	}
	if strings.TrimSpace(ev.ToolError) != "" {
		st.TDD = &ports.TDDState{
			RedAtUnix: h.now().Unix(),
			Command:   ev.Command,
			Error:     ev.ToolError,
		}
	} else {
		// GREEN achieved: clear RED lock.
		st.TDD = nil
	}
	_ = h.store.Save(st)
	return domain.AllowDecision(RuleTDDRedLock)
}

func (h *TDDRedLockHarness) handlePreWrite(repoRoot string, ev domain.Event) domain.Decision {
	if ev.VirtualFile == nil || ev.VirtualFile.Path == "" {
		return domain.AllowDecision(RuleTDDRedLock)
	}
	if skipKey := strings.TrimSpace(h.cfg.SkipEnv); skipKey != "" {
		if val := strings.TrimSpace(os.Getenv(skipKey)); val != "" && val != "0" {
			return domain.AllowDecision(RuleTDDRedLock)
		}
	}

	rel := relSlash(repoRoot, ev.VirtualFile.Path)
	if isTestFilePath(rel) || isIgnoredPath(rel, h.ignorePaths) || !isInProdPaths(rel, h.cfg.ProdPaths) {
		return domain.AllowDecision(RuleTDDRedLock)
	}
	if h.cfg.RequireExistingTests && !repoHasTests(repoRoot, h.ignorePaths) {
		return domain.AllowDecision(RuleTDDRedLock)
	}

	st, err := h.store.Load(repoRoot, ev.ConversationID)
	if err != nil {
		return domain.AllowDecision(RuleTDDRedLock)
	}
	window := int64(h.cfg.RedWindowSeconds)
	if window <= 0 {
		window = config.DefaultRedWindowSec
	}
	if st.TDD != nil && h.now().Unix()-st.TDD.RedAtUnix <= window {
		if !h.cfg.RequireRealFailure || strings.TrimSpace(st.TDD.Error) != "" {
			return domain.AllowDecision(RuleTDDRedLock)
		}
	}

	skipHint := h.cfg.SkipEnv
	if skipHint == "" {
		skipHint = "SKIP_TDD_RED_LOCK"
	}
	return domain.DenyDecision(
		RuleTDDRedLock,
		"TDD RED-Lock: run a failing test (RED) before writing production code in "+
			filepath.Base(rel)+", or set "+skipHint+"=1 for pure refactors",
	)
}

func (h *TDDRedLockHarness) matchesTestCommand(raw string) bool {
	patterns := append([]string{}, h.cfg.TestCommandPatterns...)
	patterns = append(patterns, h.extraPatterns...)
	for _, seg := range splitCommandSegments(raw) {
		tokens := stripEnvAndWrapper(strings.Fields(seg))
		if len(tokens) == 0 || tokens[0] == "git" {
			continue
		}
		joined := strings.Join(tokens, " ")
		for _, pat := range patterns {
			pTokens := strings.Fields(strings.ToLower(strings.TrimSpace(pat)))
			if len(pTokens) == 0 {
				continue
			}
			pStr := strings.Join(pTokens, " ")
			if joined == pStr || strings.HasPrefix(joined, pStr+" ") {
				return true
			}
		}
	}
	return false
}

func splitCommandSegments(cmd string) []string {
	unquoted := stripQuotedStrings(cmd)
	replacer := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	return strings.Split(replacer.Replace(unquoted), "\n")
}

func stripEnvAndWrapper(tokens []string) []string {
	i := 0
	for i < len(tokens) {
		tok := tokens[i]
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
			i++
			continue
		}
		if tok == "rtk" {
			i++
			if i < len(tokens) && tokens[i] == "proxy" {
				i++
			}
			continue
		}
		break
	}
	out := make([]string, 0, len(tokens)-i)
	for ; i < len(tokens); i++ {
		out = append(out, strings.ToLower(tokens[i]))
	}
	return out
}

func isShellInfraError(toolErr string) bool {
	low := strings.ToLower(toolErr)
	for _, marker := range shellInfraErrorMarkers {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}
