package typescript

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestTSDetect(t *testing.T) {
	for _, marker := range []string{"tsconfig.json", "package.json"} {
		t.Run(marker, func(t *testing.T) {
			dir := t.TempDir()
			a := NewAdapter(domain.TSLanguageConfig{Enabled: true, Linter: "auto"})
			if a.Detect(dir) {
				t.Fatal("expected false before marker")
			}
			if err := os.WriteFile(filepath.Join(dir, marker), []byte("{}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if !a.Detect(dir) {
				t.Fatalf("expected Detect=true for %s", marker)
			}
		})
	}
}

func TestTSPreWriteAutoBiomeAndOxlintFallback(t *testing.T) {
	a := NewAdapter(domain.TSLanguageConfig{
		Enabled:       true,
		Linter:        "auto",
		RequiredTools: []string{},
	})

	// Neither biome nor oxlint -> allow gracefully with ToolMissing
	t.Run("missing linters degrade gracefully", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		got := a.PreWrite(context.Background(), domain.VirtualFile{Path: "src/app.ts", Content: "export const x = 1;\n"}, domain.ModeHook)
		if got.Kind != domain.DecisionAllow || got.ToolMissing == "" {
			t.Fatalf("expected allow with ToolMissing when no TS linter present, got %+v", got)
		}
	})

	// Biome available in PATH -> runs biome via stdin
	t.Run("auto prefers biome when present", func(t *testing.T) {
		binDir := t.TempDir()
		biomeBin := filepath.Join(binDir, "biome")
		script := `#!/bin/sh
all=""
while IFS= read -r line || [ -n "$line" ]; do
  all="$all
$line"
done
case "$all" in
  *"debugger"*)
    echo "lint/suspicious/noDebugger"
    exit 1
    ;;
esac
exit 0
`
		if err := os.WriteFile(biomeBin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir)

		warnDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "src/app.ts", Content: "debugger;\n"}, domain.ModeHook)
		if warnDec.Kind != domain.DecisionWarn || !strings.Contains(warnDec.Reason, "noDebugger") {
			t.Fatalf("expected warn from biome in ModeHook, got %+v", warnDec)
		}
		denyDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "src/app.ts", Content: "debugger;\n"}, domain.ModeCheck)
		if denyDec.Kind != domain.DecisionDeny {
			t.Fatalf("expected deny from biome in ModeCheck, got %+v", denyDec)
		}
	})

	// Only oxlint available -> falls back to oxlint temp file
	t.Run("auto falls back to oxlint", func(t *testing.T) {
		binDir := t.TempDir()
		oxBin := filepath.Join(binDir, "oxlint")
		script := `#!/bin/sh
all=""
while IFS= read -r line || [ -n "$line" ]; do
  all="$all
$line"
done < "$1"
case "$all" in
  *"eval("*)
    echo "eslint(no-eval)"
    exit 1
    ;;
esac
exit 0
`
		if err := os.WriteFile(oxBin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir)

		warnDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "src/a.tsx", Content: "eval('x');\n"}, domain.ModeHook)
		if warnDec.Kind != domain.DecisionWarn || !strings.Contains(warnDec.Reason, "no-eval") {
			t.Fatalf("expected warn from oxlint in ModeHook, got %+v", warnDec)
		}
		okDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "src/a.tsx", Content: "export const ok = 1;\n"}, domain.ModeHook)
		if okDec.Kind != domain.DecisionAllow {
			t.Fatalf("expected allow from oxlint, got %+v", okDec)
		}
	})
}

func TestTSArchCheckDepCruiser(t *testing.T) {
	a := NewAdapter(domain.TSLanguageConfig{Enabled: true, DepCruiser: true})
	emptyRepo := t.TempDir()
	if got := a.ArchCheck(context.Background(), emptyRepo); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow when dependency-cruiser config absent, got %+v", got)
	}

	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, ".dependency-cruiser.cjs"), []byte("module.exports = {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "node_modules", ".bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	depBin := filepath.Join(repo, "node_modules", ".bin", "depcruise")
	if err := os.WriteFile(depBin, []byte("#!/bin/sh\necho 'error no-circular'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	got := a.ArchCheck(context.Background(), repo)
	if got.Kind != domain.DecisionDeny || !strings.Contains(got.Reason, "no-circular") {
		t.Fatalf("expected deny from depcruise, got %+v", got)
	}
}
