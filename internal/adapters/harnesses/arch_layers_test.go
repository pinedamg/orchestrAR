package harnesses

import (
	"context"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestArchLayerHarnessHexagonalAndClean(t *testing.T) {
	hexCfg := domain.ArchitectureConfig{Preset: "hexagonal"}
	h := NewArchLayerHarness(hexCfg, nil)

	if !h.Supports(domain.EventPreWrite) || !h.Supports(domain.EventCheck) {
		t.Fatal("expected hexagonal arch harness to support pre_write and check")
	}

	cases := []struct {
		name    string
		mode    domain.ExecutionMode
		kind    domain.EventKind
		path    string
		content string
		want    domain.DecisionKind
	}{
		{
			name:    "go domain importing adapters denies in hook",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "internal/core/domain/foo.go",
			content: "package domain\n\nimport \"github.com/pinedamg/orchestrAR/internal/adapters/state\"\n",
			want:    domain.DecisionDeny,
		},
		{
			name:    "go app importing ports allows",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "internal/core/app/service.go",
			content: "package app\n\nimport \"github.com/pinedamg/orchestrAR/internal/core/ports\"\n",
			want:    domain.DecisionAllow,
		},
		{
			name:    "go app importing adapters denies in check",
			mode:    domain.ModeCheck,
			kind:    domain.EventCheck,
			path:    "internal/core/app/service.go",
			content: "package app\n\nimport (\n\t\"context\"\n\t\"github.com/pinedamg/orchestrAR/internal/adapters/config\"\n)\n",
			want:    domain.DecisionDeny,
		},
		{
			name:    "go domain importing apple package does not false match app",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "internal/core/domain/fruit.go",
			content: "package domain\n\nimport \"github.com/example/apple/juice\"\n",
			want:    domain.DecisionAllow,
		},
		{
			name:    "python domain importing adapters denies",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "src/domain/order.py",
			content: "from src.adapters.db import repo\n",
			want:    domain.DecisionDeny,
		},
		{
			name:    "typescript domain importing infrastructure denies",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "src/domain/user.ts",
			content: "import { db } from \"../infrastructure/db\";\n",
			want:    domain.DecisionDeny,
		},
		{
			name:    "ruby domain requiring adapters denies",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "app/domain/invoice.rb",
			content: "require_relative \"../adapters/stripe\"\n",
			want:    domain.DecisionDeny,
		},
		{
			name:    "test files are exempt",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "internal/core/domain/foo_test.go",
			content: "package domain\n\nimport \"github.com/pinedamg/orchestrAR/internal/adapters/state\"\n",
			want:    domain.DecisionAllow,
		},
		{
			name:    "python test file is exempt",
			mode:    domain.ModeHook,
			kind:    domain.EventPreWrite,
			path:    "src/domain/test_order.py",
			content: "from src.adapters.db import repo\n",
			want:    domain.DecisionAllow,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := domain.Event{
				Kind:        tc.kind,
				Mode:        tc.mode,
				CWD:         "/repo",
				VirtualFile: &domain.VirtualFile{Path: tc.path, Content: tc.content},
			}
			got := h.Evaluate(context.Background(), ev)
			if got.Kind != tc.want {
				t.Fatalf("got %s (%s), want %s", got.Kind, got.Reason, tc.want)
			}
			if tc.want == domain.DecisionDeny && got.Rule != RuleArchLayers {
				t.Fatalf("got rule %q, want %q", got.Rule, RuleArchLayers)
			}
		})
	}

	// Clean preset test
	cleanHarness := NewArchLayerHarness(domain.ArchitectureConfig{Preset: "clean"}, nil)
	got := cleanHarness.Evaluate(context.Background(), domain.Event{
		Kind:        domain.EventPreWrite,
		Mode:        domain.ModeHook,
		CWD:         "/repo",
		VirtualFile: &domain.VirtualFile{Path: "src/entities/item.ts", Content: "import { create } from '../usecases/create'\n"},
	})
	if got.Kind != domain.DecisionDeny {
		t.Fatalf("expected clean architecture violation to deny, got %s", got.Kind)
	}

	// Custom layer test
	customHarness := NewArchLayerHarness(domain.ArchitectureConfig{
		Preset: "custom",
		Layers: []domain.ArchLayerRule{{
			Name:             "billing",
			Paths:            []string{"src/billing/**"},
			ForbiddenImports: []string{"analytics"},
		}},
	}, nil)
	gotCustom := customHarness.Evaluate(context.Background(), domain.Event{
		Kind:        domain.EventPreWrite,
		Mode:        domain.ModeHook,
		CWD:         "/repo",
		VirtualFile: &domain.VirtualFile{Path: "src/billing/charge.py", Content: "import src.analytics.tracker\n"},
	})
	if gotCustom.Kind != domain.DecisionDeny {
		t.Fatalf("expected custom architecture violation to deny, got %s", gotCustom.Kind)
	}
}

func TestArchLayerHarnessDisabledIsZeroCost(t *testing.T) {
	for _, preset := range []string{"", "off"} {
		h := NewArchLayerHarness(domain.ArchitectureConfig{Preset: preset}, nil)
		if h.Supports(domain.EventPreWrite) || h.Supports(domain.EventCheck) {
			t.Fatalf("expected preset %q not to support events", preset)
		}
		got := h.Evaluate(context.Background(), domain.Event{
			Kind:        domain.EventPreWrite,
			Mode:        domain.ModeHook,
			VirtualFile: &domain.VirtualFile{Path: "internal/core/domain/foo.go", Content: "import \"x/adapters\"\n"},
		})
		if got.Kind != domain.DecisionAllow {
			t.Fatalf("expected allow when disabled, got %s", got.Kind)
		}
	}
}
