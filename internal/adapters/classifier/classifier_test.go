package classifier

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestPrefilterDeterministicVerdicts(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		want Verdict
	}{
		{"read_file skipped", Input{ToolName: "read_file", FilePath: "internal/core/domain/x.go"}, VerdictNo},
		{"search_web skipped", Input{ToolName: "search_web", PromptText: "refactor domain"}, VerdictNo},
		{"non-code asset skipped", Input{ToolName: "write_file", FilePath: "assets/logo.svg"}, VerdictNo},
		{"domain path triggers YES", Input{ToolName: "edit_file", FilePath: "internal/core/domain/order.go"}, VerdictYes},
		{"ports path triggers YES", Input{ToolName: "write_file", FilePath: "internal/core/ports/store.go"}, VerdictYes},
		{"architecture prompt triggers YES", Input{ToolName: "edit_file", FilePath: "scripts/x.go", PromptText: "refactor hexagonal domain"}, VerdictYes},
		{"ambiguous edit evaluates with model", Input{ToolName: "edit_file", FilePath: "scripts/helper.py", PromptText: "adjust timeout"}, VerdictEvaluate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := Prefilter(tc.in)
			if got != tc.want {
				t.Fatalf("Prefilter(%+v) = %s, want %s", tc.in, got, tc.want)
			}
		})
	}
}

func TestEvaluateSidecarModes(t *testing.T) {
	binDir := t.TempDir()
	yesScript := filepath.Join(binDir, "yes.sh")
	noScript := filepath.Join(binDir, "no.sh")
	failScript := filepath.Join(binDir, "fail.sh")
	_ = os.WriteFile(yesScript, []byte("#!/bin/sh\necho SI\n"), 0o755)
	_ = os.WriteFile(noScript, []byte("#!/bin/sh\necho NO\n"), 0o755)
	_ = os.WriteFile(failScript, []byte("#!/bin/sh\nexit 2\n"), 0o755)

	ambiguous := Input{ToolName: "edit_file", FilePath: "scripts/helper.py", PromptText: "adjust timeout"}

	// Disabled -> VerdictNo without spawning sidecar
	if v, _ := Evaluate(context.Background(), domain.ClassifierConfig{Enabled: false, Mode: "sidecar", Command: yesScript}, ambiguous); v != VerdictNo {
		t.Fatalf("expected NO when disabled, got %s", v)
	}
	// Sidecar SI -> VerdictYes
	if v, _ := Evaluate(context.Background(), domain.ClassifierConfig{Enabled: true, Mode: "sidecar", Command: yesScript, TimeoutMS: 1000}, ambiguous); v != VerdictYes {
		t.Fatalf("expected SI from sidecar, got %s", v)
	}
	// Sidecar NO -> VerdictNo
	if v, _ := Evaluate(context.Background(), domain.ClassifierConfig{Enabled: true, Mode: "sidecar", Command: noScript, TimeoutMS: 1000}, ambiguous); v != VerdictNo {
		t.Fatalf("expected NO from sidecar, got %s", v)
	}
	// Sidecar failure degrades safely to VerdictNo
	if v, _ := Evaluate(context.Background(), domain.ClassifierConfig{Enabled: true, Mode: "sidecar", Command: failScript, TimeoutMS: 1000}, ambiguous); v != VerdictNo {
		t.Fatalf("expected NO on sidecar failure, got %s", v)
	}
}

func BenchmarkPrefilter(b *testing.B) {
	in := Input{
		ToolName:   "edit_file",
		FilePath:   "internal/adapters/harnesses/shell_safety.go",
		PromptText: "tighten AST flag expansion for git push",
	}
	for i := 0; i < b.N; i++ {
		_, _ = Prefilter(in)
	}
}
