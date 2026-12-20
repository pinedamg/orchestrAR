package golang

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestGoAdapterPreWrite(t *testing.T) {
	adapter := NewAdapter(domain.GoLanguageConfig{
		Enabled:       true,
		GoFmt:         true,
		GoVet:         true,
		AstGrep:       false,
		RequiredTools: []string{"gofmt", "go"},
	})

	// Non-Go files are skipped.
	d := adapter.PreWrite(context.Background(), domain.VirtualFile{Path: "README.md", Content: "# hi"}, domain.ModeHook)
	if d.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow for non-go file, got %s", d.Kind)
	}

	// Properly formatted Go passes.
	valid := "package sample\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"
	d = adapter.PreWrite(context.Background(), domain.VirtualFile{Path: "add.go", Content: valid}, domain.ModeCheck)
	if d.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow for formatted Go, got %s (%s)", d.Kind, d.Reason)
	}

	// Unformatted Go warns in hook mode and denies in check mode.
	unformatted := "package sample\nfunc Add(a,b int) int {return a+b}\n"
	if got := adapter.PreWrite(context.Background(), domain.VirtualFile{Path: "add.go", Content: unformatted}, domain.ModeHook); got.Kind != domain.DecisionWarn {
		t.Fatalf("expected warn in hook mode, got %s", got.Kind)
	}
	if got := adapter.PreWrite(context.Background(), domain.VirtualFile{Path: "add.go", Content: unformatted}, domain.ModeCheck); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny in check mode, got %s", got.Kind)
	}

	// Syntax error always denies.
	broken := "package sample\nfunc Broken( {\n"
	if got := adapter.PreWrite(context.Background(), domain.VirtualFile{Path: "broken.go", Content: broken}, domain.ModeHook); got.Kind != domain.DecisionDeny {
		t.Fatalf("expected deny for syntax error, got %s", got.Kind)
	}
}

func TestGoAdapterMissingOptionalAstGrep(t *testing.T) {
	adapter := NewAdapter(domain.GoLanguageConfig{
		Enabled:       true,
		GoFmt:         false,
		AstGrep:       true,
		RequiredTools: []string{"gofmt", "go"},
	})
	d := adapter.PreWrite(context.Background(), domain.VirtualFile{Path: "a.go", Content: "package a\n"}, domain.ModeHook)
	if d.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow when optional ast-grep missing, got %s", d.Kind)
	}
}

func TestFindBinarySkipsWrapperAndFallsBackToHome(t *testing.T) {
	base := t.TempDir()
	wrapperDir := filepath.Join(base, ".gemini", "antigravity-cli", "bin")
	realDir := filepath.Join(base, "realbin")
	homeDir := filepath.Join(base, "home")
	fallbackDir := filepath.Join(homeDir, ".local", "go", "bin")
	for _, dir := range []string{wrapperDir, realDir, fallbackDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	writeExec := func(dir, name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	writeExec(wrapperDir, "faketool")
	realBin := writeExec(realDir, "faketool")
	fallbackBin := writeExec(fallbackDir, "onlyhome")

	t.Setenv("HOME", homeDir)
	t.Setenv("PATH", wrapperDir+string(os.PathListSeparator)+realDir)

	if got := findBinary("faketool"); got != realBin {
		t.Fatalf("expected wrapper skipped and real binary %q returned, got %q", realBin, got)
	}
	if got := findBinary("onlyhome"); got != fallbackBin {
		t.Fatalf("expected home fallback %q returned, got %q", fallbackBin, got)
	}
}
