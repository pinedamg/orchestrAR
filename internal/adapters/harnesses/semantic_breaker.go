package harnesses

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const (
	RuleSemanticBreaker = "semantic_breaker"
	shingleK            = 3
	maxRecentActions    = 5
)

var (
	isoTSRe       = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[tT\s]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?`)
	bracketTSRe   = regexp.MustCompile(`\[timestamp:[^\]]*\]`)
	ephemeralRe   = regexp.MustCompile(`/(?:tmp|var|private)/[^\s]+`)
	digestTimeout = 1500 * time.Millisecond
)

// SemanticBreakerHarness detects stagnant non-convergent loops using Jaccard k-shingles
// and git working-tree digests (ported from v1 SemanticCircuitBreaker).
// Zero-cost when disabled: Supports returns false before touching disk or git.
type SemanticBreakerHarness struct {
	cfg        domain.BreakerConfig
	store      ports.StateStore
	digestFunc func(repoRoot string) string
}

// NewSemanticBreakerHarness constructs a SemanticBreakerHarness.
func NewSemanticBreakerHarness(cfg domain.BreakerConfig, store ports.StateStore) *SemanticBreakerHarness {
	return &SemanticBreakerHarness{
		cfg:        cfg,
		store:      store,
		digestFunc: gitStatusDigest,
	}
}

func (h *SemanticBreakerHarness) Name() string { return RuleSemanticBreaker }

func (h *SemanticBreakerHarness) Supports(kind domain.EventKind) bool {
	if !h.cfg.Enabled {
		return false
	}
	return kind == domain.EventPreCommand || kind == domain.EventPreWrite || kind == domain.EventPostCommand
}

func (h *SemanticBreakerHarness) Evaluate(_ context.Context, ev domain.Event) domain.Decision {
	if !h.cfg.Enabled || ev.Mode != domain.ModeHook || h.store == nil {
		return domain.AllowDecision(RuleSemanticBreaker)
	}
	repoRoot := config.ResolveRepoRoot(ev.CWD)
	st, err := h.store.Load(repoRoot, ev.ConversationID)
	if err != nil {
		return domain.AllowDecision(RuleSemanticBreaker)
	}
	if st.Breaker == nil {
		st.Breaker = &ports.BreakerState{}
	}

	action := describeAction(ev)
	if action == "" {
		return domain.AllowDecision(RuleSemanticBreaker)
	}

	if ev.Kind == domain.EventPostCommand {
		return h.handlePostCommand(st, action, ev.ToolError)
	}
	return h.handlePreTool(st, repoRoot, action)
}

func (h *SemanticBreakerHarness) handlePostCommand(st ports.SessionState, action, toolErr string) domain.Decision {
	digest := h.digestFunc(st.RepoRoot)
	threshold := h.threshold()
	sim := maxSimilarity(st.Breaker.RecentActions, action)

	digestChanged := st.Breaker.LastDigest != "" && digest != st.Breaker.LastDigest
	if strings.TrimSpace(toolErr) == "" && (digestChanged || sim < threshold) {
		st.Breaker.StagnantCount = 0
		st.Breaker.LastDigest = digest
		st.Breaker.RecentActions = []string{action}
		_ = h.store.Save(st)
		return domain.AllowDecision(RuleSemanticBreaker)
	}

	if st.Breaker.LastDigest == "" || st.Breaker.LastDigest == digest {
		if strings.TrimSpace(toolErr) != "" || sim >= threshold {
			st.Breaker.StagnantCount++
		}
	} else {
		st.Breaker.StagnantCount = 1
	}
	st.Breaker.LastDigest = digest
	st.Breaker.RecentActions = appendAction(st.Breaker.RecentActions, action)
	_ = h.store.Save(st)
	return domain.AllowDecision(RuleSemanticBreaker)
}

func (h *SemanticBreakerHarness) handlePreTool(st ports.SessionState, repoRoot, action string) domain.Decision {
	if st.Breaker.StagnantCount == 0 && len(st.Breaker.RecentActions) == 0 {
		return domain.AllowDecision(RuleSemanticBreaker)
	}
	digest := h.digestFunc(repoRoot)
	if st.Breaker.LastDigest != "" && digest != st.Breaker.LastDigest {
		st.Breaker.StagnantCount = 0
		st.Breaker.LastDigest = digest
		st.Breaker.RecentActions = []string{action}
		_ = h.store.Save(st)
		return domain.AllowDecision(RuleSemanticBreaker)
	}

	maxTurns := h.cfg.MaxStagnantTurns
	if maxTurns <= 0 {
		maxTurns = config.DefaultBreakerMaxTurns
	}
	sim := maxSimilarity(st.Breaker.RecentActions, action)
	if sim >= h.threshold() && st.Breaker.StagnantCount >= maxTurns-1 {
		msg := fmt.Sprintf(
			"semantic circuit breaker tripped: %d stagnant similar attempts (similarity=%.2f, digest=%s)",
			st.Breaker.StagnantCount+1, sim, digest,
		)
		if strings.EqualFold(h.cfg.Action, string(domain.DecisionWarn)) {
			return domain.WarnDecision(RuleSemanticBreaker, msg)
		}
		return domain.DenyDecision(RuleSemanticBreaker, msg)
	}
	return domain.AllowDecision(RuleSemanticBreaker)
}

func (h *SemanticBreakerHarness) threshold() float64 {
	if h.cfg.SimilarityThreshold <= 0 {
		return config.DefaultBreakerSim
	}
	return h.cfg.SimilarityThreshold
}

func describeAction(ev domain.Event) string {
	if ev.Command != "" {
		return "cmd:" + ev.Command
	}
	if ev.VirtualFile != nil && ev.VirtualFile.Path != "" {
		return "write:" + ev.VirtualFile.Path + ":" + ev.VirtualFile.Content
	}
	return ""
}

// ShingleSimilarity computes pure-Go k-shingle Jaccard similarity between normalized strings.
func ShingleSimilarity(a, b string, k int) float64 {
	na, nb := normalizeText(a), normalizeText(b)
	if na == "" && nb == "" {
		return 1.0
	}
	if na == "" || nb == "" {
		return 0.0
	}
	sa, sb := buildShingles(na, k), buildShingles(nb, k)
	inter := 0
	for s := range sa {
		if sb[s] {
			inter++
		}
	}
	union := len(sa) + len(sb) - inter
	if union == 0 {
		return 1.0
	}
	return float64(inter) / float64(union)
}

func normalizeText(s string) string {
	t := strings.ToLower(s)
	t = bracketTSRe.ReplaceAllString(t, " ")
	t = isoTSRe.ReplaceAllString(t, " ")
	t = ephemeralRe.ReplaceAllString(t, " ")
	var b strings.Builder
	prevSpace := true
	for _, r := range t {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
			prevSpace = false
		} else if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func buildShingles(norm string, k int) map[string]bool {
	out := make(map[string]bool)
	words := strings.Fields(norm)
	if len(words) >= k {
		for i := 0; i <= len(words)-k; i++ {
			out[strings.Join(words[i:i+k], "\x00")] = true
		}
		return out
	}
	runes := []rune(norm)
	if len(runes) >= k {
		for i := 0; i <= len(runes)-k; i++ {
			out[string(runes[i:i+k])] = true
		}
		return out
	}
	out[norm] = true
	return out
}

func maxSimilarity(recent []string, candidate string) float64 {
	best := 0.0
	for _, prev := range recent {
		if s := ShingleSimilarity(prev, candidate, shingleK); s > best {
			best = s
		}
	}
	return best
}

func appendAction(recent []string, action string) []string {
	recent = append(recent, action)
	if len(recent) > maxRecentActions {
		return recent[len(recent)-maxRecentActions:]
	}
	return recent
}

func gitStatusDigest(repoRoot string) string {
	ctx, cancel := context.WithTimeout(context.Background(), digestTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return "nogit"
	}
	sum := sha256.Sum256(out)
	return hex.EncodeToString(sum[:])[:12]
}
