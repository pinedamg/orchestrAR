package classifier

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const defaultSidecarTimeoutMS = 500

// Evaluate runs Level 0 Prefilter and, only when VerdictEvaluate and enabled in sidecar mode,
// delegates to an external local classifier process (preserving CGO_ENABLED=0).
func Evaluate(ctx context.Context, cfg domain.ClassifierConfig, in Input) (Verdict, string) {
	v, reason := Prefilter(in)
	if v != VerdictEvaluate {
		return v, reason
	}
	if !cfg.Enabled || strings.ToLower(strings.TrimSpace(cfg.Mode)) != "sidecar" || strings.TrimSpace(cfg.Command) == "" {
		return VerdictNo, "sidecar disabled; defaulting ambiguous edit to NO"
	}

	timeoutMS := cfg.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = defaultSidecarTimeoutMS
	}
	tctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	payload, err := json.Marshal(in)
	if err != nil {
		return VerdictNo, "marshal classifier input failed; defaulting to NO"
	}

	cmd := exec.CommandContext(tctx, "sh", "-c", cfg.Command)
	cmd.Stdin = bytes.NewReader(payload)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return VerdictNo, "sidecar failed or timed out; defaulting to NO"
	}

	raw := strings.ToUpper(strings.TrimSpace(stdout.String()))
	switch {
	case strings.HasPrefix(raw, "SI"), strings.HasPrefix(raw, "YES"):
		return VerdictYes, "sidecar classified YES"
	default:
		return VerdictNo, "sidecar classified NO"
	}
}
