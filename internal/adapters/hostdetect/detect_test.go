package hostdetect

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func createExec(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write exec %s: %v", p, err)
	}
	return p
}

func TestDetectNone(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	got := Detect(Env{HomeDir: home, PathEnv: bin})
	if len(got) != 3 {
		t.Fatalf("expected 3 hosts, got %d", len(got))
	}
	wantOrder := []HostID{HostAntigravity, HostClaude, HostCodex}
	for i, h := range got {
		if h.ID != wantOrder[i] {
			t.Errorf("index %d: want %s, got %s", i, wantOrder[i], h.ID)
		}
		if h.Detected || h.DirFound || h.BinPath != "" {
			t.Errorf("expected %s undetected, got %+v", h.ID, h)
		}
		if h.Reason == "" {
			t.Errorf("expected non-empty reason for %s", h.ID)
		}
	}
	if got[0].TargetPath != filepath.Join(home, ".gemini", "config", "plugins", "orchestrar") {
		t.Errorf("unexpected antigravity target: %s", got[0].TargetPath)
	}
	if got[1].TargetPath != filepath.Join(home, ".claude", "settings.json") {
		t.Errorf("unexpected claude target: %s", got[1].TargetPath)
	}
	if got[2].TargetPath != filepath.Join(home, ".codex", "hooks.json") {
		t.Errorf("unexpected codex target: %s", got[2].TargetPath)
	}
}

func TestDetectEmptyHomeDir(t *testing.T) {
	got := Detect(Env{HomeDir: "", PathEnv: t.TempDir()})
	if len(got) != 3 {
		t.Fatalf("expected 3 hosts, got %d", len(got))
	}
	for _, h := range got {
		if h.TargetPath != "" {
			t.Errorf("%s: expected empty TargetPath when HomeDir is empty, got %q", h.ID, h.TargetPath)
		}
	}
}

func TestDetectAntigravityDirVariants(t *testing.T) {
	variants := []string{
		filepath.Join(".gemini", "config"),
		filepath.Join(".gemini", "antigravity-cli"),
		filepath.Join(".gemini", "antigravity"),
		filepath.Join(".gemini", "antigravity-ide"),
	}
	for _, rel := range variants {
		t.Run(rel, func(t *testing.T) {
			home := t.TempDir()
			if err := os.MkdirAll(filepath.Join(home, rel), 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			got := Detect(Env{HomeDir: home, PathEnv: t.TempDir()})
			ag := got[0]
			if !ag.Detected || !ag.DirFound || ag.BinPath != "" {
				t.Fatalf("expected dir-only detection for %s, got %+v", rel, ag)
			}
			if got[1].Detected || got[2].Detected {
				t.Fatalf("other hosts should not be detected: %+v", got)
			}
		})
	}
}

func TestDetectDirOnlyClaudeAndCodex(t *testing.T) {
	home := t.TempDir()
	for _, rel := range []string{".claude", ".codex"} {
		if err := os.MkdirAll(filepath.Join(home, rel), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
	}
	got := Detect(Env{HomeDir: home, PathEnv: t.TempDir()})
	if got[0].Detected {
		t.Errorf("antigravity should not be detected")
	}
	if !got[1].Detected || !got[1].DirFound || got[1].BinPath != "" {
		t.Errorf("claude dir-only failed: %+v", got[1])
	}
	if !got[2].Detected || !got[2].DirFound || got[2].BinPath != "" {
		t.Errorf("codex dir-only failed: %+v", got[2])
	}
}

func TestDetectBinaryOnly(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	agy := createExec(t, bin, "agy")
	claude := createExec(t, bin, "claude")
	codex := createExec(t, bin, "codex")

	got := Detect(Env{HomeDir: home, PathEnv: bin})
	wantBins := []string{agy, claude, codex}
	for i, h := range got {
		if !h.Detected || h.DirFound || h.BinPath != wantBins[i] {
			t.Errorf("%s: want bin=%s dir=false detected=true, got %+v", h.ID, wantBins[i], h)
		}
	}
}

func TestDetectAllDetected(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	for _, rel := range []string{filepath.Join(".gemini", "config"), ".claude", ".codex"} {
		if err := os.MkdirAll(filepath.Join(home, rel), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
	}
	createExec(t, bin, "agy")
	createExec(t, bin, "claude")
	createExec(t, bin, "codex")

	got := Detect(Env{HomeDir: home, PathEnv: bin})
	for _, h := range got {
		if !h.Detected || !h.DirFound || h.BinPath == "" {
			t.Errorf("expected full detection for %s, got %+v", h.ID, h)
		}
	}
}

func TestParseHostSelection(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []HostID
		wantErr bool
	}{
		{name: "single antigravity", input: "antigravity", want: []HostID{HostAntigravity}},
		{name: "single claude", input: " CLAUDE ", want: []HostID{HostClaude}},
		{name: "single codex", input: "Codex", want: []HostID{HostCodex}},
		{name: "all", input: "all", want: []HostID{HostAntigravity, HostClaude, HostCodex}},
		{name: "comma canonical dedup", input: "codex, antigravity, codex, claude", want: []HostID{HostAntigravity, HostClaude, HostCodex}},
		{name: "all mixed", input: "claude,ALL", want: []HostID{HostAntigravity, HostClaude, HostCodex}},
		{name: "empty", input: "   ", wantErr: true},
		{name: "empty token", input: "claude,,codex", wantErr: true},
		{name: "invalid", input: "claude,unknown", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseHostSelection(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %v", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("input %q: want %v, got %v", tc.input, tc.want, got)
			}
		})
	}
}
