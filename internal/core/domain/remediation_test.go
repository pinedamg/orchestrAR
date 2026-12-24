package domain

import (
	"strings"
	"testing"
)

func TestFormatRemediationAndHelpers(t *testing.T) {
	msg := FormatRemediation("shell_safety", "grouped -f flag detected in git push -uf", "use --force-with-lease or ask user approval")
	for _, part := range []string{"shell_safety", "grouped -f flag detected", "Remediation:", "use --force-with-lease"} {
		if !strings.Contains(msg, part) {
			t.Fatalf("expected remediation message to contain %q, got %q", part, msg)
		}
	}

	d := DenyWithRemediation("anti_cheat", "governance file orchestrar.toml is locked", "ask the user to run: orchestrar unlock --ttl 15m")
	if d.Kind != DecisionDeny || d.Rule != "anti_cheat" || !strings.Contains(d.Reason, "orchestrar unlock --ttl 15m") {
		t.Fatalf("unexpected DenyWithRemediation: %+v", d)
	}

	fa := ForceAskWithRemediation("shell_safety", "mutating coolify deploy", "confirm deployment target before running")
	if fa.Kind != DecisionForceAsk || fa.Rule != "shell_safety" || !strings.Contains(fa.Reason, "confirm deployment target") {
		t.Fatalf("unexpected ForceAskWithRemediation: %+v", fa)
	}
}
