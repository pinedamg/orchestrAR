package domain

import "testing"

func TestPrecedenceOrder(t *testing.T) {
	if Precedence(DecisionDeny) <= Precedence(DecisionForceAsk) {
		t.Fatal("expected deny > force_ask")
	}
	if Precedence(DecisionForceAsk) <= Precedence(DecisionWarn) {
		t.Fatal("expected force_ask > warn")
	}
	if Precedence(DecisionWarn) <= Precedence(DecisionAllow) {
		t.Fatal("expected warn > allow")
	}
}

func TestMergeDecisions(t *testing.T) {
	cases := []struct {
		name     string
		input    []Decision
		wantKind DecisionKind
		wantRule string
	}{
		{name: "empty defaults allow", input: nil, wantKind: DecisionAllow},
		{
			name: "warn beats allow",
			input: []Decision{
				AllowDecision("a"),
				WarnDecision("b", "format issue"),
			},
			wantKind: DecisionWarn,
			wantRule: "b",
		},
		{
			name: "force_ask beats warn",
			input: []Decision{
				WarnDecision("w", "warning"),
				ForceAskDecision("s", "push main"),
			},
			wantKind: DecisionForceAsk,
			wantRule: "s",
		},
		{
			name: "deny beats force_ask and joins rules",
			input: []Decision{
				ForceAskDecision("s", "push main"),
				DenyDecision("d1", "too long"),
				DenyDecision("d2", "bad cmd"),
			},
			wantKind: DecisionDeny,
			wantRule: "d1,d2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MergeDecisions(tc.input)
			if got.Kind != tc.wantKind {
				t.Fatalf("got kind %q, want %q", got.Kind, tc.wantKind)
			}
			if tc.wantRule != "" && got.Rule != tc.wantRule {
				t.Fatalf("got rule %q, want %q", got.Rule, tc.wantRule)
			}
		})
	}
}
