package domain

import (
	"fmt"
	"strings"
)

// FormatRemediation formats a standardized remediation prompt explaining:
// (1) rule infringed, (2) concrete cause, and (3) minimal action or exact command.
func FormatRemediation(rule, cause, action string) string {
	r := strings.TrimSpace(rule)
	if r == "" {
		r = "governance"
	}
	c := strings.TrimRight(strings.TrimSpace(cause), ". ")
	a := strings.TrimSpace(action)
	if a == "" {
		return fmt.Sprintf("[%s] %s.", r, c)
	}
	return fmt.Sprintf("[%s] %s. Remediation: %s", r, c, a)
}

// DenyWithRemediation returns a DecisionDeny carrying a standardized remediation prompt.
func DenyWithRemediation(rule, cause, action string) Decision {
	return Decision{
		Kind:   DecisionDeny,
		Rule:   rule,
		Reason: FormatRemediation(rule, cause, action),
	}
}

// ForceAskWithRemediation returns a DecisionForceAsk carrying a standardized remediation prompt.
func ForceAskWithRemediation(rule, cause, action string) Decision {
	return Decision{
		Kind:   DecisionForceAsk,
		Rule:   rule,
		Reason: FormatRemediation(rule, cause, action),
	}
}
