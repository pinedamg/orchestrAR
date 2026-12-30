package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func readJSONMap(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	return out
}

func TestMergeManagedHooksCreatesNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	desired := map[string][]map[string]any{
		"PreToolUse": {
			{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "orchestrar hook --pre"}}},
		},
	}
	defaults := map[string]any{"$schema": "https://example.com/schema.json"}

	bak, err := MergeManagedHooks(path, desired, defaults)
	if err != nil {
		t.Fatalf("MergeManagedHooks: %v", err)
	}
	if bak != "" {
		t.Fatalf("expected no backup for new file, got %q", bak)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(raw) == 0 || raw[len(raw)-1] != '\n' {
		t.Fatalf("expected newline-terminated JSON")
	}
	got := readJSONMap(t, path)
	if got["$schema"] != "https://example.com/schema.json" {
		t.Fatalf("missing default $schema: %v", got)
	}
}

func TestMergeManagedHooksPreservesUserDataAndIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	initial := `{
  "$schema": "https://custom.schema",
  "permissions": {"allow": ["Read"]},
  "env": {"FOO": "bar"},
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo user-hook"}]},
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "orchestrar hook --old"}]},
      {"matcher": "Write", "hooks": [{"type": "command", "command": "/usr/bin/orchestrar.exe hook --win"}]}
    ]
  }
}
`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	desired := map[string][]map[string]any{
		"PreToolUse": {
			{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "orchestrar hook --pre"}}},
		},
	}
	defaults := map[string]any{"$schema": "https://default.schema"}

	bak, err := MergeManagedHooks(path, desired, defaults)
	if err != nil {
		t.Fatalf("first merge: %v", err)
	}
	if bak != path+".bak" {
		t.Fatalf("expected backup %s, got %q", path+".bak", bak)
	}
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("backup missing: %v", err)
	}

	// Re-merge to verify idempotency.
	if _, err := MergeManagedHooks(path, desired, defaults); err != nil {
		t.Fatalf("second merge: %v", err)
	}

	got := readJSONMap(t, path)
	if got["$schema"] != "https://custom.schema" {
		t.Fatalf("should preserve existing $schema, got %v", got["$schema"])
	}
	if _, ok := got["permissions"]; !ok {
		t.Fatalf("permissions lost: %v", got)
	}
	if _, ok := got["env"]; !ok {
		t.Fatalf("env lost: %v", got)
	}
	hooks := got["hooks"].(map[string]any)
	pre := hooks["PreToolUse"].([]any)
	if len(pre) != 2 {
		t.Fatalf("expected 1 user + 1 orchestrAR group, got %d: %v", len(pre), pre)
	}
}

func TestMergeManagedHooksMalformedJSONFailSafe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.json")
	bad := "{not valid json"
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := MergeManagedHooks(path, nil, nil); err == nil {
		t.Fatalf("expected error on malformed JSON")
	}
	after, _ := os.ReadFile(path)
	if string(after) != bad {
		t.Fatalf("file was mutated on malformed JSON: %q", string(after))
	}
}

func TestRemoveManagedHooks(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.json")
	removed, bak, err := RemoveManagedHooks(missing)
	if err != nil || removed || bak != "" {
		t.Fatalf("missing file: got (%v, %q, %v)", removed, bak, err)
	}

	path := filepath.Join(dir, "settings.json")
	initial := `{
  "permissions": {"allow": ["Read"]},
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo keep-me"}, {"type": "command", "command": "orchestrar hook --pre"}]}
    ],
    "Stop": [
      {"matcher": "*", "hooks": [{"type": "command", "command": "orchestrar hook --stop"}]}
    ]
  }
}
`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	removed, bak, err = RemoveManagedHooks(path)
	if err != nil || !removed || bak != path+".bak" {
		t.Fatalf("remove: got (%v, %q, %v)", removed, bak, err)
	}
	got := readJSONMap(t, path)
	if _, ok := got["permissions"]; !ok {
		t.Fatalf("permissions lost")
	}
	hooks := got["hooks"].(map[string]any)
	if _, ok := hooks["Stop"]; ok {
		t.Fatalf("empty Stop event key should be deleted: %v", hooks)
	}
	pre := hooks["PreToolUse"].([]any)
	if len(pre) != 1 {
		t.Fatalf("expected 1 PreToolUse group left, got %v", pre)
	}

	// Second removal is a no-op.
	removed, bak, err = RemoveManagedHooks(path)
	if err != nil || removed || bak != "" {
		t.Fatalf("second remove should be no-op: got (%v, %q, %v)", removed, bak, err)
	}
}

func TestRemoveManagedHooksMalformedJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, _, err := RemoveManagedHooks(path); err == nil {
		t.Fatalf("expected error on malformed JSON")
	}
}

func TestMergeManagedHooksRejectsInvalidHooksShapes(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"non-map hooks", `{"hooks":"not-a-map","keep":true}`},
		{"non-slice event", `{"hooks":{"PreToolUse":"not-a-slice"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(tc.raw), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			desired := map[string][]map[string]any{
				"PreToolUse": {{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "orchestrar hook --pre"}}}},
			}
			if _, err := MergeManagedHooks(path, desired, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			after, _ := os.ReadFile(path)
			if string(after) != tc.raw {
				t.Fatalf("file was modified on error: %q", string(after))
			}
		})
	}
}

func TestMergePreservesPermissionsAndOriginalBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	initial := `{"secret":true,"hooks":{}}` + "\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	desired := map[string][]map[string]any{
		"PreToolUse": {{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": `"/my dir/orchestrar" hook --pre`}}}},
	}
	bak, err := MergeManagedHooks(path, desired, nil)
	if err != nil {
		t.Fatalf("first merge: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 preserved, got %o", info.Mode().Perm())
	}
	// Second merge must NOT overwrite original backup.
	if _, err := MergeManagedHooks(path, desired, nil); err != nil {
		t.Fatalf("second merge: %v", err)
	}
	bakData, _ := os.ReadFile(bak)
	if string(bakData) != initial {
		t.Fatalf("backup overwritten on 2nd merge: got %q", string(bakData))
	}
	// Quoted path with spaces must be detected and removed, deleting empty hooks key.
	removed, _, err := RemoveManagedHooks(path)
	if err != nil || !removed {
		t.Fatalf("expected quoted hook removed, got removed=%v err=%v", removed, err)
	}
	got := readJSONMap(t, path)
	if _, ok := got["hooks"]; ok {
		t.Fatalf("expected empty hooks key deleted, got %v", got)
	}
}
