package python

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestPythonDetect(t *testing.T) {
	for _, marker := range []string{"pyproject.toml", "setup.py", "requirements.txt"} {
		t.Run(marker, func(t *testing.T) {
			dir := t.TempDir()
			a := NewAdapter(domain.PythonLanguageConfig{Enabled: true})
			if a.Detect(dir) {
				t.Fatal("expected false before marker file")
			}
			if err := os.WriteFile(filepath.Join(dir, marker), []byte("# marker\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if !a.Detect(dir) {
				t.Fatalf("expected Detect=true for %s", marker)
			}
		})
	}
	disabled := NewAdapter(domain.PythonLanguageConfig{Enabled: false})
	if disabled.Detect(t.TempDir()) {
		t.Fatal("expected Detect=false when disabled")
	}
}

func TestPythonPreWriteWithFakeAndMissingRuff(t *testing.T) {
	a := NewAdapter(domain.PythonLanguageConfig{
		Enabled:       true,
		Ruff:          true,
		RuffSelect:    []string{"E9", "F", "C901", "BLE001", "S110"},
		RequiredTools: []string{"ruff"},
	})

	// Non-python skipped
	if got := a.PreWrite(context.Background(), domain.VirtualFile{Path: "main.go", Content: "package main"}, domain.ModeCheck); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow for non-python file, got %s", got.Kind)
	}

	// Missing ruff in empty PATH -> allow in hook with ToolMissing, deny in check
	t.Run("missing ruff degrades gracefully in hook and denies in check", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		hookDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "app.py", Content: "x = 1\n"}, domain.ModeHook)
		if hookDec.Kind != domain.DecisionAllow || hookDec.ToolMissing != "ruff" {
			t.Fatalf("expected hook allow with ToolMissing=ruff, got %+v", hookDec)
		}
		checkDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "app.py", Content: "x = 1\n"}, domain.ModeCheck)
		if checkDec.Kind != domain.DecisionDeny || checkDec.ToolMissing != "ruff" {
			t.Fatalf("expected check deny with ToolMissing=ruff, got %+v", checkDec)
		}
	})

	// Fake ruff in PATH
	t.Run("fake ruff passes and fails on violation", func(t *testing.T) {
		binDir := t.TempDir()
		ruffScript := filepath.Join(binDir, "ruff")
		script := `#!/bin/sh
all=""
while IFS= read -r line || [ -n "$line" ]; do
  all="$all
$line"
done
case "$all" in
  *"except Exception:"*)
    echo "app.py:3:8: BLE001 Do not catch blind exception"
    exit 1
    ;;
esac
exit 0
`
		if err := os.WriteFile(ruffScript, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir)

		okDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "app.py", Content: "def ok():\n    return 1\n"}, domain.ModeHook)
		if okDec.Kind != domain.DecisionAllow {
			t.Fatalf("expected allow from fake ruff, got %s (%s)", okDec.Kind, okDec.Reason)
		}

		badDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "app.py", Content: "try:\n    pass\nexcept Exception:\n    pass\n"}, domain.ModeHook)
		if badDec.Kind != domain.DecisionDeny || !strings.Contains(badDec.Reason, "BLE001") {
			t.Fatalf("expected deny with BLE001 from fake ruff, got %+v", badDec)
		}
	})

	// Real ruff if installed on machine
	if realRuff := config.FindToolBinary("ruff"); realRuff != "" {
		t.Run("real ruff smoke", func(t *testing.T) {
			t.Setenv("PATH", filepath.Dir(realRuff))
			synErr := a.PreWrite(context.Background(), domain.VirtualFile{Path: "broken.py", Content: "def f(\n"}, domain.ModeHook)
			if synErr.Kind != domain.DecisionDeny {
				t.Fatalf("expected real ruff to deny invalid syntax, got %+v", synErr)
			}
			clean := a.PreWrite(context.Background(), domain.VirtualFile{Path: "ok.py", Content: "def add(a: int, b: int) -> int:\n    return a + b\n"}, domain.ModeHook)
			if clean.Kind != domain.DecisionAllow {
				t.Fatalf("expected real ruff to allow clean python, got %+v", clean)
			}
		})
	}
}

func TestPythonArchCheck(t *testing.T) {
	a := NewAdapter(domain.PythonLanguageConfig{Enabled: true, ImportLinter: true})

	// Without .importlinter or [tool.importlinter] -> skip (allow)
	emptyRepo := t.TempDir()
	if got := a.ArchCheck(context.Background(), emptyRepo); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow when import-linter unconfigured, got %+v", got)
	}

	// With .importlinter -> invokes lint-imports
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, ".importlinter"), []byte("[importlinter]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	lintBin := filepath.Join(binDir, "lint-imports")
	if err := os.WriteFile(lintBin, []byte("#!/bin/sh\necho 'Broken contract'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	got := a.ArchCheck(context.Background(), repo)
	if got.Kind != domain.DecisionDeny || !strings.Contains(got.Reason, "Broken contract") {
		t.Fatalf("expected deny from lint-imports, got %+v", got)
	}
}
