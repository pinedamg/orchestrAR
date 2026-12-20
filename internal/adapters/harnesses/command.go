package harnesses

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const defaultCommandTimeoutMS = 2000

// CommandHarness invokes a user-configured external executable using the
// Event JSON (stdin) -> Decision JSON (stdout) protocol.
type CommandHarness struct {
	cfg domain.ExternalHarnessConfig
}

// NewCommandHarness constructs a CommandHarness from orchestrar.toml config.
func NewCommandHarness(cfg domain.ExternalHarnessConfig) *CommandHarness {
	return &CommandHarness{cfg: cfg}
}

func (h *CommandHarness) Name() string {
	if h.cfg.Name != "" {
		return h.cfg.Name
	}
	return "external-command"
}

func (h *CommandHarness) Supports(kind domain.EventKind) bool {
	if !h.cfg.Enabled || h.cfg.Command == "" {
		return false
	}
	for _, e := range h.cfg.Events {
		if domain.EventKind(e) == kind {
			return true
		}
	}
	return false
}

func (h *CommandHarness) Evaluate(ctx context.Context, ev domain.Event) domain.Decision {
	timeoutMS := h.cfg.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = defaultCommandTimeoutMS
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	payload, err := json.Marshal(ev)
	if err != nil {
		return h.failureDecision(ev.Mode, fmt.Sprintf("marshal event: %v", err))
	}

	cmd := exec.CommandContext(runCtx, "sh", "-c", h.cfg.Command)
	if ev.CWD != "" {
		cmd.Dir = ev.CWD
	}
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return h.failureDecision(ev.Mode, fmt.Sprintf("external harness timed out after %dms", timeoutMS))
		}
		return h.failureDecision(ev.Mode, fmt.Sprintf("external harness failed: %v", err))
	}

	var d domain.Decision
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &d); err != nil {
		return h.failureDecision(ev.Mode, fmt.Sprintf("invalid JSON from external harness: %v", err))
	}
	if d.Kind == "" {
		d.Kind = domain.DecisionAllow
	}
	if d.Rule == "" {
		d.Rule = h.Name()
	}
	return d
}

func (h *CommandHarness) failureDecision(mode domain.ExecutionMode, reason string) domain.Decision {
	if mode == domain.ModeCheck {
		return domain.DenyDecision(h.Name(), reason)
	}
	return domain.WarnDecision(h.Name(), reason)
}
