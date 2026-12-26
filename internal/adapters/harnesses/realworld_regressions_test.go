package harnesses

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestAntiCheatWorkflowAndSkipRegressions(t *testing.T) {
	repo := t.TempDir()
	wfDir := filepath.Join(repo, ".github", "workflows")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	relWF := "name: Release\non: [push]\njobs:\n  build:\n    runs-on: ubuntu-latest\n"
	if err := os.WriteFile(filepath.Join(wfDir, "release.yml"), []byte(relWF), 0o644); err != nil {
		t.Fatal(err)
	}
	govWF := "name: CI\nsteps:\n  - run: ./bin/orchestrar check ./...\n"
	if err := os.WriteFile(filepath.Join(wfDir, "ci.yml"), []byte(govWF), 0o644); err != nil {
		t.Fatal(err)
	}

	h := NewAntiCheatHarness(domain.AntiCheatConfig{
		Enabled:             true,
		ProtectedPaths:      []string{"orchestrar.toml", "hooks.json", "lefthook.yml", ".github/workflows/**"},
		ProtectTests:        true,
		BlockSuppressions:   true,
		BlockAssertionDrop:  true,
		DefaultLeaseMinutes: 15,
	}, nil)

	// Non-orchestrAR workflow (release.yml) must be allowed even when .github/workflows/** is listed.
	d := h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite,
		Mode: domain.ModeHook,
		CWD:  repo,
		VirtualFile: &domain.VirtualFile{
			Path:    ".github/workflows/release.yml",
			Exists:  true,
			Content: relWF + "    steps: []\n",
		},
	})
	if d.Kind != domain.DecisionAllow {
		t.Fatalf("expected non-governance release.yml allow, got %s (%s)", d.Kind, d.Reason)
	}

	// Governance workflow mentioning orchestrar must remain locked.
	d = h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite,
		Mode: domain.ModeHook,
		CWD:  repo,
		VirtualFile: &domain.VirtualFile{
			Path:    ".github/workflows/ci.yml",
			Exists:  true,
			Content: "name: CI\nsteps: []\n",
		},
	})
	if d.Kind != domain.DecisionDeny {
		t.Fatalf("expected orchestrAR workflow ci.yml deny, got %s (%s)", d.Kind, d.Reason)
	}

	// Collection skip(1) in Dart/TS tests must NOT be flagged as a skipped test.
	skipCall := "." + "skip" + "(1)"
	d = h.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventPreWrite,
		Mode: domain.ModeHook,
		CWD:  repo,
		VirtualFile: &domain.VirtualFile{
			Path:    "test/foo_test.dart",
			Exists:  false,
			Content: "void main() { final rest = items" + skipCall + ".toList(); expect(rest.length, 1); }\n",
		},
	})
	if d.Kind != domain.DecisionAllow {
		t.Fatalf("expected items%s allow, got %s (%s)", skipCall, d.Kind, d.Reason)
	}

	// Actual skipped or focused JS test calls must still be denied.
	for _, snippet := range []string{
		"test" + "." + "skip" + `("disabled", () => {});`,
		"describe" + "." + "only" + `("focused", () => {});`,
	} {
		d = h.Evaluate(context.Background(), domain.Event{
			Kind: domain.EventPreWrite,
			Mode: domain.ModeHook,
			CWD:  repo,
			VirtualFile: &domain.VirtualFile{
				Path:    "src/app.test.ts",
				Exists:  false,
				Content: snippet,
			},
		})
		if d.Kind != domain.DecisionDeny {
			t.Fatalf("expected %q to be denied, got %s", snippet, d.Kind)
		}
	}
}

func TestShellSafetyRealWorldRegressions(t *testing.T) {
	h := NewShellSafetyHarness(domain.SafetyConfig{
		BlockNoVerify:             true,
		BlockForegroundDevServers: true,
		RequireSudoAskpass:        true,
		DenyPatterns:              []string{`rm -rf /`, `git reset --hard`, `curl .* \| (ba|z)?sh`},
		ForceAskPatterns:          []string{`git push .* (main|master)`, `prisma migrate`, `coolify`, `wrangler (deploy|delete)`},
	})

	cases := []struct {
		name string
		cmd  string
		want domain.DecisionKind
	}{
		{"node inline containing coolify", `node -e 'const u = "https://deploy.example/coolify"; console.log(1)'`, domain.DecisionAllow},
		{"bash -c readonly coolify", `bash -c '/home/u/.local/bin/coolify app env list app123'`, domain.DecisionAllow},
		{"bash -c mutating coolify", `bash -c '/home/u/.local/bin/coolify deploy app123'`, domain.DecisionForceAsk},
		{"bash -c git no-verify", `bash -c 'git commit --no-verify -m x'`, domain.DecisionDeny},
		{"coolify help is readonly", `/home/u/.local/bin/coolify app env create --help`, domain.DecisionAllow},
		{"rm -rf node_modules", `rm -rf node_modules`, domain.DecisionAllow},
		{"rm -rf dist wildcard", `rm -rf backend/internal/webui/dist/*`, domain.DecisionAllow},
		{"rm -rf tmp subpath denied", `rm -rf /tmp/concierge-model`, domain.DecisionDeny},
		{"rm -rf root denied", `rm -rf /`, domain.DecisionDeny},
		{"rm -rf dot denied", `rm -rf .`, domain.DecisionDeny},
		{"rm -rf src denied", `rm -rf src`, domain.DecisionDeny},
		{"rm -rf tmp root denied", `rm -rf /tmp`, domain.DecisionDeny},
		{"rm -rf traversal denied", `rm -rf ../node_modules`, domain.DecisionDeny},
		{"flutter build web allowed", `flutter build web --release`, domain.DecisionAllow},
		{"flutter test allowed", `flutter test`, domain.DecisionAllow},
		{"vite build allowed", `vite build`, domain.DecisionAllow},
		{"flask db upgrade allowed", `flask db upgrade`, domain.DecisionAllow},
		{"npm test allowed", `npm test`, domain.DecisionAllow},
		{"flutter run denied", `flutter run`, domain.DecisionDeny},
		{"vite bare denied", `vite`, domain.DecisionDeny},
		{"vite dev denied", `vite dev`, domain.DecisionDeny},
		{"flask run denied", `flask run`, domain.DecisionDeny},
		{"npm run dev denied", `npm run dev`, domain.DecisionDeny},
		{"pnpm dev denied", `pnpm dev`, domain.DecisionDeny},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := h.Evaluate(context.Background(), domain.Event{
				Kind:     domain.EventPreCommand,
				Mode:     domain.ModeHook,
				Command:  tc.cmd,
				IsDaemon: false,
			})
			if d.Kind != tc.want {
				t.Fatalf("cmd=%q got %s, want %s (reason=%s)", tc.cmd, d.Kind, tc.want, d.Reason)
			}
		})
	}
}
