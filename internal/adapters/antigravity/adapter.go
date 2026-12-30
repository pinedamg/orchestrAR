package antigravity

import (
	"bytes"
	"fmt"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

type sessionStartResponse struct {
	InjectSteps []injectedStep `json:"injectSteps,omitempty"`
}

type injectedStep struct {
	SystemMessage injectedSystemMessage `json:"systemMessage"`
}

type injectedSystemMessage struct {
	SystemMessage string            `json:"systemMessage"`
	Metadata      map[string]string `json:"metadata,omitempty"`
}

// Adapter implements hookio.HostAdapter for Google Antigravity CLI's native
// hook contract (camelCase protojson, force_ask, zero-token injectSteps).
type Adapter struct{}

// NewAdapter returns a hookio.HostAdapter backed by the native Antigravity contract.
func NewAdapter() hookio.HostAdapter {
	return Adapter{}
}

func (Adapter) Name() string { return "antigravity" }

func (Adapter) ParsePreToolUse(raw []byte) (domain.Event, bool, error) {
	return ParsePreToolUse(raw)
}

func (Adapter) ParsePostToolUse(raw []byte) (domain.Event, bool, error) {
	return ParsePostToolUse(raw)
}

// ParseStop decodes Antigravity Stop stdin JSON. ShortCircuit is always false so
// stopgate preserves its existing multi-retry counter semantics.
func (Adapter) ParseStop(raw []byte) (hookio.StopRequest, error) {
	p, err := ParseStop(raw)
	if err != nil {
		return hookio.StopRequest{}, err
	}
	return hookio.StopRequest{
		ConversationID:     p.ConversationID,
		CWD:                p.CWD,
		ModelName:          p.ModelName,
		Provider:           "antigravity",
		TerminationReason:  p.TerminationReason,
		ContinuationActive: p.ContinuationActive,
		ShortCircuit:       false,
	}, nil
}

func (Adapter) ParseSessionStart(raw []byte) (domain.Event, error) {
	return ParseSessionStart(raw)
}

func (Adapter) RenderPreDecision(d domain.Decision) hookio.HookOutput {
	var warnBuf bytes.Buffer
	resp := RenderHookResponse(d, &warnBuf)
	return hookio.HookOutput{
		Stdout:   hookio.MarshalJSONLine(resp),
		Stderr:   warnBuf.String(),
		ExitCode: 0,
	}
}

func (Adapter) RenderPrePanic(r any) hookio.HookOutput {
	d := domain.DenyWithRemediation(
		"orchestrar_hook",
		fmt.Sprintf("internal hook panic: %v", r),
		"check orchestrar health and inspect the command/payload before retrying",
	)
	return hookio.HookOutput{
		Stdout:   hookio.MarshalJSONLine(HookResponse{Decision: string(d.Kind), Reason: d.Reason}),
		Stderr:   fmt.Sprintf("[orchestrAR] recovered panic: %v\n", r),
		ExitCode: 0,
	}
}

func (Adapter) RenderPostOutput() hookio.HookOutput {
	return hookio.HookOutput{
		Stdout:   []byte("{}\n"),
		ExitCode: 0,
	}
}

func (Adapter) RenderStopResult(res hookio.StopResult) hookio.HookOutput {
	return hookio.HookOutput{
		Stdout:   hookio.MarshalJSONLine(StopResponse{Decision: res.Decision, Reason: res.Reason}),
		ExitCode: 0,
	}
}

func (Adapter) RenderSessionBanner(markdown string) hookio.HookOutput {
	if markdown == "" {
		return hookio.HookOutput{
			Stdout:   []byte("{}\n"),
			ExitCode: 0,
		}
	}
	return hookio.HookOutput{
		Stdout: hookio.MarshalJSONLine(sessionStartResponse{
			InjectSteps: []injectedStep{
				{
					SystemMessage: injectedSystemMessage{
						SystemMessage: "",
						Metadata:      map[string]string{"user_markdown": markdown},
					},
				},
			},
		}),
		ExitCode: 0,
	}
}
