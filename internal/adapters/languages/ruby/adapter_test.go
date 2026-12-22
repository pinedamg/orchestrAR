package ruby

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestRubyDetect(t *testing.T) {
	for _, marker := range []string{"Gemfile", "Rakefile", ".ruby-version"} {
		t.Run(marker, func(t *testing.T) {
			dir := t.TempDir()
			a := NewAdapter(domain.RubyLanguageConfig{Enabled: true})
			if a.Detect(dir) {
				t.Fatal("expected false before marker")
			}
			if err := os.WriteFile(filepath.Join(dir, marker), []byte("# marker\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if !a.Detect(dir) {
				t.Fatalf("expected Detect=true for %s", marker)
			}
		})
	}
}

func TestRubyPreWriteSyntaxAndRuboCop(t *testing.T) {
	a := NewAdapter(domain.RubyLanguageConfig{
		Enabled:       true,
		SyntaxCheck:   true,
		RuboCop:       true,
		RequiredTools: []string{"ruby"},
	})

	// Missing both tools in empty PATH
	t.Run("missing tools degrade in hook and deny required ruby in check", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		hookDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "app.rb", Content: "puts 'ok'\n"}, domain.ModeHook)
		if hookDec.Kind != domain.DecisionAllow || hookDec.ToolMissing == "" {
			t.Fatalf("expected allow with ToolMissing in hook, got %+v", hookDec)
		}
		checkDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "app.rb", Content: "puts 'ok'\n"}, domain.ModeCheck)
		if checkDec.Kind != domain.DecisionDeny || !strings.Contains(checkDec.ToolMissing, "ruby") {
			t.Fatalf("expected deny for missing required ruby in check, got %+v", checkDec)
		}
	})

	// Fake ruby + rubocop (or real ruby if present)
	t.Run("syntax error denies and rubocop warns in hook / denies in check", func(t *testing.T) {
		binDir := t.TempDir()
		rubyPath := config.FindToolBinary("ruby")
		if rubyPath == "" {
			fakeRuby := filepath.Join(binDir, "ruby")
			rubyScript := `#!/bin/sh
all=""
while IFS= read -r line || [ -n "$line" ]; do
  all="$all
$line"
done
case "$all" in
  *"def broken"*)
    echo "syntax error" >&2
    exit 1
    ;;
esac
exit 0
`
			if err := os.WriteFile(fakeRuby, []byte(rubyScript), 0o755); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.Symlink(rubyPath, filepath.Join(binDir, "ruby")); err != nil {
				t.Fatal(err)
			}
		}
		fakeRubocop := filepath.Join(binDir, "rubocop")
		rcScript := `#!/bin/sh
all=""
while IFS= read -r line || [ -n "$line" ]; do
  all="$all
$line"
done
case "$all" in
  *"unused = 1"*)
    echo "W: Lint/UselessAssignment: unused = 1"
    exit 1
    ;;
esac
exit 0
`
		if err := os.WriteFile(fakeRubocop, []byte(rcScript), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir)

		synBad := a.PreWrite(context.Background(), domain.VirtualFile{Path: "bad.rb", Content: "def broken(\n"}, domain.ModeHook)
		if synBad.Kind != domain.DecisionDeny {
			t.Fatalf("expected deny for syntax error, got %+v", synBad)
		}

		warnDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "warn.rb", Content: "def ok\n  unused = 1\nend\n"}, domain.ModeHook)
		if warnDec.Kind != domain.DecisionWarn || !strings.Contains(warnDec.Reason, "UselessAssignment") {
			t.Fatalf("expected warn from rubocop in ModeHook, got %+v", warnDec)
		}

		denyDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "warn.rb", Content: "def ok\n  unused = 1\nend\n"}, domain.ModeCheck)
		if denyDec.Kind != domain.DecisionDeny {
			t.Fatalf("expected deny from rubocop in ModeCheck, got %+v", denyDec)
		}

		okDec := a.PreWrite(context.Background(), domain.VirtualFile{Path: "clean.rb", Content: "def ok\n  1\nend\n"}, domain.ModeHook)
		if okDec.Kind != domain.DecisionAllow {
			t.Fatalf("expected allow for clean ruby, got %+v", okDec)
		}
	})
}

func TestRubyArchCheckPackwerk(t *testing.T) {
	a := NewAdapter(domain.RubyLanguageConfig{Enabled: true, Packwerk: true})
	emptyRepo := t.TempDir()
	if got := a.ArchCheck(context.Background(), emptyRepo); got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow when packwerk.yml missing, got %+v", got)
	}

	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "packwerk.yml"), []byte("include:\n- '**/*.rb'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	pwBin := filepath.Join(binDir, "packwerk")
	if err := os.WriteFile(pwBin, []byte("#!/bin/sh\necho 'Privacy violation'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	got := a.ArchCheck(context.Background(), repo)
	if got.Kind != domain.DecisionDeny || !strings.Contains(got.Reason, "Privacy violation") {
		t.Fatalf("expected deny from packwerk, got %+v", got)
	}
}
