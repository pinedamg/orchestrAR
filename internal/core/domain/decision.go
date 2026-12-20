package domain

import "strings"

// DecisionKind represents the governance outcome of a harness or language adapter.
type DecisionKind string

const (
	DecisionAllow    DecisionKind = "allow"
	DecisionWarn     DecisionKind = "warn"
	DecisionForceAsk DecisionKind = "force_ask"
	DecisionDeny     DecisionKind = "deny"
)

const (
	precedenceAllow    = 1
	precedenceWarn     = 2
	precedenceForceAsk = 3
	precedenceDeny     = 4
)

// Precedence returns the numeric priority for strict decision aggregation.
// Precedence order is deny > force_ask > warn > allow.
func Precedence(kind DecisionKind) int {
	switch kind {
	case DecisionDeny:
		return precedenceDeny
	case DecisionForceAsk:
		return precedenceForceAsk
	case DecisionWarn:
		return precedenceWarn
	default:
		return precedenceAllow
	}
}

// Decision is the typed result returned by any harness, adapter, or the dispatcher.
type Decision struct {
	Kind        DecisionKind   `json:"decision"`
	Rule        string         `json:"rule,omitempty"`
	Reason      string         `json:"reason,omitempty"`
	LatencyMS   float64        `json:"latency_ms,omitempty"`
	ToolMissing string         `json:"tool_missing,omitempty"`
	Overwrite   map[string]any `json:"overwrite,omitempty"`
}

// AllowDecision constructs an allow decision for the given rule.
func AllowDecision(rule string) Decision {
	return Decision{Kind: DecisionAllow, Rule: rule}
}

// WarnDecision constructs a non-blocking warning decision.
func WarnDecision(rule, reason string) Decision {
	return Decision{Kind: DecisionWarn, Rule: rule, Reason: reason}
}

// ForceAskDecision constructs a decision that forces explicit user approval.
func ForceAskDecision(rule, reason string) Decision {
	return Decision{Kind: DecisionForceAsk, Rule: rule, Reason: reason}
}

// DenyDecision constructs a blocking decision.
func DenyDecision(rule, reason string) Decision {
	return Decision{Kind: DecisionDeny, Rule: rule, Reason: reason}
}

// MergeDecisions combines multiple decisions using strict precedence
// (deny > force_ask > warn > allow) and joins reasons from the winning tier.
func MergeDecisions(decisions []Decision) Decision {
	if len(decisions) == 0 {
		return AllowDecision("dispatcher")
	}

	best := DecisionAllow
	bestRank := Precedence(DecisionAllow)
	var rules []string
	var reasons []string
	var missing []string
	var overwrite map[string]any

	for _, d := range decisions {
		if d.ToolMissing != "" {
			missing = append(missing, d.ToolMissing)
		}
		if len(d.Overwrite) > 0 {
			if overwrite == nil {
				overwrite = make(map[string]any)
			}
			for k, v := range d.Overwrite {
				overwrite[k] = v
			}
		}
		rank := Precedence(d.Kind)
		if rank > bestRank {
			best = d.Kind
			bestRank = rank
			rules = nil
			reasons = nil
		}
		if rank == bestRank && bestRank > precedenceAllow {
			if d.Rule != "" {
				rules = append(rules, d.Rule)
			}
			if d.Reason != "" {
				reasons = append(reasons, d.Reason)
			}
		}
	}

	return Decision{
		Kind:        best,
		Rule:        strings.Join(rules, ","),
		Reason:      strings.Join(reasons, "; "),
		ToolMissing: strings.Join(missing, ","),
		Overwrite:   overwrite,
	}
}
