package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestUnlockAndModeCLIAndState(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	orig, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", dataDir, "unlock", "--ttl", "15m"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("unlock failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "unlocked") {
		t.Fatalf("unexpected unlock output: %q", out.String())
	}

	if code := run([]string{"--data-dir", dataDir, "unlock", "--ttl", "bad"}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatal("expected invalid TTL to fail")
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--data-dir", dataDir, "mode", "fix"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mode fix failed: %s", errBuf.String())
	}
	if code := run([]string{"--data-dir", dataDir, "mode", "bogus"}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatal("expected invalid mode to fail")
	}

	out.Reset()
	if code := run([]string{"--data-dir", dataDir, "state"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("state failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "mode=fix") || !strings.Contains(out.String(), "ACTIVE") {
		t.Fatalf("expected state output to show mode=fix and ACTIVE unlock lease, got:\n%s", out.String())
	}

	out.Reset()
	if code := run([]string{"--data-dir", dataDir, "mode", "normal"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mode normal failed: %s", errBuf.String())
	}
}

func TestHookStopCommand(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	payload := `{"conversationId":"c-stop","cwd":"` + repo + `","terminationReason":"USER_CANCELED","fullyIdle":true}`
	var out, errBuf bytes.Buffer
	code := run([]string{"--data-dir", dataDir, "hook", "--stop"}, strings.NewReader(payload), &out, &errBuf)
	if code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected exit 0 and {}, got code=%d out=%q err=%s", code, out.String(), errBuf.String())
	}
}

func TestHookPreAndStopAgentPluginsFormat(t *testing.T) {
	dataDir := t.TempDir()
	prePayload := `{"conversation_id":"ap-1","tool_profile":"shell","command":"rm -rf /tmp/x"}`
	var out, errBuf bytes.Buffer
	code := run([]string{"--data-dir", dataDir, "hook", "--pre", "--format", "agentplugins"}, strings.NewReader(prePayload), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"decision":"deny"`) {
		t.Fatalf("expected exit 0 and deny in agentplugins format, got code=%d out=%q err=%s", code, out.String(), errBuf.String())
	}

	out.Reset()
	stopPayload := `{"conversation_id":"ap-1","cwd":"` + t.TempDir() + `","termination_reason":"USER_CANCELED"}`
	code = run([]string{"--data-dir", dataDir, "hook", "--stop", "--format=agentplugins"}, strings.NewReader(stopPayload), &out, &errBuf)
	if code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected exit 0 and {} for agentplugins stop, got code=%d out=%q err=%s", code, out.String(), errBuf.String())
	}
}
