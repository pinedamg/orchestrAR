package main

import (
	"encoding/json"
	"io"

	"github.com/pinedamg/orchestrAR/internal/adapters/harnesses"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/golang"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/python"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/ruby"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/typescript"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func buildDispatcher(cfg domain.Config, dataDir string) (*app.Dispatcher, []ports.LanguageAdapter) {
	store := state.NewFileStore(dataDir)

	var langs []ports.LanguageAdapter
	var extraTestCmds [][]string
	if cfg.Languages.Go.Enabled {
		a := golang.NewAdapter(cfg.Languages.Go)
		langs = append(langs, a)
		extraTestCmds = append(extraTestCmds, a.TestCommand())
	}
	if cfg.Languages.Python.Enabled {
		a := python.NewAdapter(cfg.Languages.Python)
		langs = append(langs, a)
		extraTestCmds = append(extraTestCmds, a.TestCommand())
	}
	if cfg.Languages.Ruby.Enabled {
		a := ruby.NewAdapter(cfg.Languages.Ruby)
		langs = append(langs, a)
		extraTestCmds = append(extraTestCmds, a.TestCommand())
	}
	if cfg.Languages.TypeScript.Enabled {
		a := typescript.NewAdapter(cfg.Languages.TypeScript)
		langs = append(langs, a)
		extraTestCmds = append(extraTestCmds, a.TestCommand())
	}

	var h []ports.Harness
	h = append(h, harnesses.NewLineBudgetHarness(cfg.Limits))
	h = append(h, harnesses.NewShellSafetyHarness(cfg.Safety))
	h = append(h, harnesses.NewTDDRedLockHarness(cfg.TDD, cfg.Limits.IgnorePaths, store, extraTestCmds...))
	h = append(h, harnesses.NewBDDSpecGateHarness(cfg.SpecGate, cfg.Limits.IgnorePaths))
	h = append(h, harnesses.NewSemanticBreakerHarness(cfg.Breaker, store))
	h = append(h, harnesses.NewAntiCheatHarness(cfg.AntiCheat, store))
	h = append(h, harnesses.NewArchLayerHarness(cfg.Architecture, cfg.Limits.IgnorePaths))

	for _, ext := range cfg.Harnesses.External {
		if ext.Enabled {
			h = append(h, harnesses.NewCommandHarness(ext))
		}
	}

	var sink ports.EventSink
	if cfg.Telemetry.Enabled {
		sink = telemetry.NewJSONLSink(telemetry.EventsPath(dataDir), cfg.Telemetry.MaxFileMB)
	}
	return app.NewDispatcher(h, langs, sink), langs
}

func writeJSON(w io.Writer, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		_, _ = io.WriteString(w, "{\"decision\":\"allow\"}\n")
		return
	}
	_, _ = w.Write(append(data, '\n'))
}
