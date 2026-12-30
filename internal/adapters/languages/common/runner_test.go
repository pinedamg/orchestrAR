package common

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestMissingToolDecision(t *testing.T) {
	req := []string{"ruff"}

	hookDec := MissingToolDecision("python", "ruff", domain.ModeHook, req)
	if hookDec.Kind != domain.DecisionAllow || hookDec.ToolMissing != "ruff" {
		t.Fatalf("expected hook ModeHook to allow with ToolMissing=ruff, got %+v", hookDec)
	}

	checkReq := MissingToolDecision("python", "ruff", domain.ModeCheck, req)
	if checkReq.Kind != domain.DecisionDeny || checkReq.ToolMissing != "ruff" {
		t.Fatalf("expected ModeCheck required tool to deny, got %+v", checkReq)
	}

	checkOpt := MissingToolDecision("python", "ast-grep", domain.ModeCheck, req)
	if checkOpt.Kind != domain.DecisionAllow || checkOpt.ToolMissing != "ast-grep" {
		t.Fatalf("expected ModeCheck optional tool to allow, got %+v", checkOpt)
	}
}

func TestHasAnyFileAndHasExtension(t *testing.T) {
	dir := t.TempDir()
	if HasAnyFile(dir, "pyproject.toml", "setup.py") {
		t.Fatal("expected false in empty dir")
	}
	if err := os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[project]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasAnyFile(dir, "setup.py", "pyproject.toml") {
		t.Fatal("expected true when pyproject.toml exists")
	}

	if !HasExtension("app/Main.PY", ".py", ".pyi") {
		t.Fatal("expected case-insensitive extension match")
	}
	if HasExtension("README.md", ".py", ".pyi") {
		t.Fatal("expected false for .md")
	}
}

func TestResolveAstGrepArgs(t *testing.T) {
	t.Run("finds sgconfig.yml in ancestor dir", func(t *testing.T) {
		root := t.TempDir()
		cfgPath := filepath.Join(root, "sgconfig.yml")
		if err := os.WriteFile(cfgPath, []byte("ruleDirs: [rules]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sub := filepath.Join(root, "internal", "pkg")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		args, workDir := resolveAstGrepArgs(filepath.Join(sub, "file.go"))
		if workDir != root {
			t.Fatalf("workDir = %q, want %q", workDir, root)
		}
		if len(args) != 3 || args[0] != "scan" || args[1] != "--config" || args[2] != cfgPath {
			t.Fatalf("args = %v, want [scan --config %s]", args, cfgPath)
		}
	})

	t.Run("finds .orchestrar/sgconfig.yml", func(t *testing.T) {
		root := t.TempDir()
		orchDir := filepath.Join(root, ".orchestrar")
		if err := os.MkdirAll(orchDir, 0o755); err != nil {
			t.Fatal(err)
		}
		cfgPath := filepath.Join(orchDir, "sgconfig.yml")
		if err := os.WriteFile(cfgPath, []byte("ruleDirs: [rules]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		args, workDir := resolveAstGrepArgs(filepath.Join(root, "main.go"))
		if workDir != root {
			t.Fatalf("workDir = %q, want %q", workDir, root)
		}
		if len(args) != 3 || args[0] != "scan" || args[1] != "--config" || args[2] != cfgPath {
			t.Fatalf("args = %v, want [scan --config %s]", args, cfgPath)
		}
	})

	t.Run("falls back to plain scan when absent", func(t *testing.T) {
		root := t.TempDir()
		args, workDir := resolveAstGrepArgs(filepath.Join(root, "main.go"))
		if workDir != "" {
			t.Fatalf("workDir = %q, want empty", workDir)
		}
		if len(args) != 1 || args[0] != "scan" {
			t.Fatalf("args = %v, want [scan]", args)
		}
	})
}
