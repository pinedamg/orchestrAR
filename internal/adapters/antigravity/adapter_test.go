package antigravity

import (
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestHostAdapterInterface(t *testing.T) {
	a := NewAdapter()
	if a.Name() != "antigravity" {
		t.Fatalf("expected name antigravity, got %q", a.Name())
	}
	out := a.RenderPreDecision(domain.ForceAskDecision("shell_safety", "confirm push"))
	if out.ExitCode != 0 || !strings.Contains(string(out.Stdout), `"force_ask"`) {
		t.Fatalf("unexpected force_ask output: %+v stdout=%q", out, string(out.Stdout))
	}
	panicOut := a.RenderPrePanic("boom")
	if panicOut.ExitCode != 0 || !strings.Contains(string(panicOut.Stdout), `"deny"`) {
		t.Fatalf("unexpected panic output: %+v stdout=%q", panicOut, string(panicOut.Stdout))
	}
	req, err := a.ParseStop([]byte(`{"conversationId":"c1","continuationActive":true}`))
	if err != nil || !req.ContinuationActive || req.ShortCircuit {
		t.Fatalf("unexpected stop req: %+v err=%v", req, err)
	}
	banner := a.RenderSessionBanner("hello")
	if banner.ExitCode != 0 || !strings.Contains(string(banner.Stdout), "user_markdown") {
		t.Fatalf("unexpected banner output: %+v stdout=%q", banner, string(banner.Stdout))
	}
	if post := a.RenderPostOutput(); post.ExitCode != 0 || string(post.Stdout) != "{}\n" {
		t.Fatalf("unexpected post output: %+v", post)
	}
	stop := a.RenderStopResult(hookio.StopResult{Decision: "continue", Reason: "fix"})
	if stop.ExitCode != 0 || !strings.Contains(string(stop.Stdout), `"continue"`) {
		t.Fatalf("unexpected stop result: %+v stdout=%q", stop, string(stop.Stdout))
	}
}
