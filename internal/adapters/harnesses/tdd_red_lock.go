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

	repoRoot := strings.TrimSpace(ev.RepoRoot)
	if repoRoot == "" {
		repoRoot = config.ResolveRepoRoot(ev.CWD)
	}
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

	st, err := h.store.Load(repoRoot, ev.ConversationID)
	if err != nil {
		return domain.AllowDecision(RuleTDDRedLock)
	}
	now := h.now().Unix()

	if strings.TrimSpace(ev.ToolError) != "" {
		if isShellInfraError(ev.ToolError) {
			return domain.AllowDecision(RuleTDDRedLock)
		}
		st.TDD = &ports.TDDState{
			RedAtUnix: now,
			Command:   ev.Command,
			Error:     ev.ToolError,
		}
		_ = h.store.Save(st)
		return domain.AllowDecision(RuleTDDRedLock)
	}

	if strings.TrimSpace(ev.TranscriptPath) == "" || ev.StepIdx <= 0 {
		// Direct unit test or host without step-indexed transcript: passing command clears RED lock.
		st.TDD = nil
		_ = h.store.Save(st)
		return domain.AllowDecision(RuleTDDRedLock)
	}

	outcome, errSummary := lookupTranscriptOutcome(ev.TranscriptPath, ev.StepIdx)
	switch outcome {
	case outcomeInfraError:
		return domain.AllowDecision(RuleTDDRedLock)
	case outcomeFailed:
		st.TDD = &ports.TDDState{
			RedAtUnix: now,
			Command:   ev.Command,
			Error:     errSummary,
		}
	case outcomePassed:
		st.TDD = nil
	case outcomeNotFound:
		var prevRedAt int64
		var prevErr string
		if st.TDD != nil {
			prevRedAt = st.TDD.RedAtUnix
			prevErr = st.TDD.Error
		}
		st.TDD = &ports.TDDState{
			RedAtUnix:      prevRedAt,
			Command:        ev.Command,
			Error:          prevErr,
			PendingStepIdx: ev.StepIdx,
			PendingAtUnix:  now,
			TranscriptPath: ev.TranscriptPath,
		}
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
	st = h.resolvePendingTranscript(st, ev.TranscriptPath)

	window := int64(h.cfg.RedWindowSeconds)
	if window <= 0 {
		window = config.DefaultRedWindowSec
	}
	if st.TDD != nil && st.TDD.RedAtUnix > 0 && h.now().Unix()-st.TDD.RedAtUnix <= window {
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

func (h *TDDRedLockHarness) resolvePendingTranscript(st ports.SessionState, fallbackPath string) ports.SessionState {
	if st.TDD == nil || st.TDD.PendingStepIdx <= 0 {
		return st
	}
	tp := st.TDD.TranscriptPath
	if tp == "" {
		tp = fallbackPath
	}
	outcome, errSummary := lookupTranscriptOutcome(tp, st.TDD.PendingStepIdx)
	switch outcome {
	case outcomeFailed:
		st.TDD = &ports.TDDState{
			RedAtUnix: st.TDD.PendingAtUnix,
			Command:   st.TDD.Command,
			Error:     errSummary,
		}
		_ = h.store.Save(st)
	case outcomePassed:
		st.TDD = nil
		_ = h.store.Save(st)
	case outcomeInfraError:
		st.TDD.PendingStepIdx = 0
		st.TDD.PendingAtUnix = 0
		if st.TDD.RedAtUnix == 0 {
			st.TDD = nil
		}
		_ = h.store.Save(st)
	}
	return st
}

func (h *TDDRedLockHarness) matchesTestCommand(raw string) bool {
	patterns := append([]string{}, h.cfg.TestCommandPatterns...)
	patterns = append(patterns, h.extraPatterns...)
	segs := splitCommandSegments(raw)
	var last string
	for i := len(segs) - 1; i >= 0; i-- {
		if strings.TrimSpace(segs[i]) != "" {
			last = segs[i]
			break
		}
	}
	if last == "" {
		return false
	}
	tokens := stripEnvAndWrapper(strings.Fields(last))
	if len(tokens) == 0 || tokens[0] == "git" {
		return false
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
		base := strings.ToLower(filepath.Base(filepath.ToSlash(tok)))
		switch base {
		case "rtk":
			i++
			if i < len(tokens) && strings.ToLower(tokens[i]) == "proxy" {
				i++
			}
			continue
		case "env", "npx":
			i++
			continue
		case "uv", "poetry":
			i++
			if i < len(tokens) && strings.ToLower(tokens[i]) == "run" {
				i++
			}
			continue
		}
		break
	}
	out := make([]string, 0, len(tokens)-i)
	for ; i < len(tokens); i++ {
		tok := strings.ToLower(tokens[i])
		if len(out) == 0 {
			tok = filepath.Base(filepath.ToSlash(tok))
		}
		out = append(out, tok)
	}
	return out
}
