package hookio_test

import (
	"bytes"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestCountLinesAndApplyReplace(t *testing.T) {
	if got := hookio.CountLines(""); got != 0 {
		t.Fatalf("expected 0, got %d", got)
	}
	if got := hookio.CountLines("a\nb\n"); got != 2 {
		t.Fatalf("expected 2, got %d", got)
	}
	if got := hookio.ApplyReplace("foo foo", "foo", "bar", false); got != "bar foo" {
		t.Fatalf("expected single replace 'bar foo', got %q", got)
	}
	if got := hookio.ApplyReplace("foo foo", "foo", "bar", true); got != "bar bar" {
		t.Fatalf("expected replaceAll 'bar bar', got %q", got)
	}
}

func TestWriteOutputAndHelpers(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := hookio.WriteOutput(hookio.HookOutput{
		Stdout:   []byte(`{"ok":true}` + "\n"),
		Stderr:   "warn\n",
		ExitCode: 2,
	}, &stdout, &stderr)
	if code != 2 || stderr.String() != "warn\n" || stdout.String() != "{\"ok\":true}\n" {
		t.Fatalf("unexpected WriteOutput: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	ev := hookio.NewPreCommandEvent(hookio.EventMeta{CWD: "/tmp", ToolName: "Bash"}, "git status", false)
	if ev.Kind != domain.EventPreCommand || ev.Command != "git status" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestFirstStringSkipsEmpty(t *testing.T) {
	m := map[string]any{"a": "", "b": "val"}
	if got := hookio.FirstString(m, "a", "b"); got != "val" {
		t.Fatalf("expected 'val', got %q", got)
	}
}

func TestDetectEnvBypassAnyTruthy(t *testing.T) {
	t.Setenv("SKIP_TDD_RED_LOCK", "true")
	if got := hookio.DetectEnvBypass(); got != "SKIP_TDD_RED_LOCK" {
		t.Fatalf("expected SKIP_TDD_RED_LOCK for 'true', got %q", got)
	}
	t.Setenv("SKIP_TDD_RED_LOCK", "0")
	t.Setenv("ORCHESTRAR_SKIP_SPEC", "yes")
	if got := hookio.DetectEnvBypass(); got != "ORCHESTRAR_SKIP_SPEC" {
		t.Fatalf("expected ORCHESTRAR_SKIP_SPEC for 'yes', got %q", got)
	}
}

func TestQuoteBinPath(t *testing.T) {
	if got := hookio.QuoteBinPath("/usr/local/bin/orchestrar"); got != "/usr/local/bin/orchestrar" {
		t.Fatalf("simple path should not be quoted, got %q", got)
	}
	if got := hookio.QuoteBinPath("/opt/my tools/orchestrar"); got != `"/opt/my tools/orchestrar"` {
		t.Fatalf("path with space should be quoted, got %q", got)
	}
	if got := hookio.QuoteBinPath("/opt/bin$1/orchestrar"); got[0] != '"' {
		t.Fatalf("path with metachar should be quoted, got %q", got)
	}
}
