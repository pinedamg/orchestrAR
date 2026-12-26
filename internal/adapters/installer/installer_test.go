package installer_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pinedamg/orchestrAR/internal/adapters/installer"
)

func sampleBundle() fstest.MapFS {
	return fstest.MapFS{
		"plugin.json":                       {Data: []byte(`{"name":"orchestrar"}`)},
		"hooks.json":                        {Data: []byte(`{"hooks":{}}`)},
		"orchestrar.toml":                   {Data: []byte("[limits]\nmax_file_lines = 300\n")},
		"assets/logo.svg":                   {Data: []byte(`<svg></svg>`)},
		"schemas/orchestrar.schema.json":    {Data: []byte(`{"$schema":"http://json-schema.org/draft-07/schema#"}`)},
		"skills/spec-tdd-workflow/SKILL.md": {Data: []byte("# spec-tdd-workflow\n")},
		"workflows/spec_tdd_loop.py":        {Data: []byte("# workflow\n")},
		"sidecars/dashboard/sidecar.json":   {Data: []byte(`{"command":"node"}`)},
		"sidecars/launch.mjs":               {Data: []byte("// launcher\n")},
	}
}

func writeDummyBin(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestInstallExtractsBundleAndLinksBinary(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	binDir := filepath.Join(tmp, "bin")
	srcBin := filepath.Join(tmp, "src-orchestrar")
	writeDummyBin(t, srcBin, "#!/bin/sh\necho ok\n")

	res, err := installer.Install(installer.Options{
		PluginDir:    pluginDir,
		BinDir:       binDir,
		SourceBinary: srcBin,
		Version:      "v2.0.0-test",
		Bundle:       sampleBundle(),
	})
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if res.PluginDir != pluginDir || res.BinDir != binDir {
		t.Fatalf("unexpected result dirs: %+v", res)
	}

	wantFiles := []string{
		"plugin.json",
		"hooks.json",
		"orchestrar.toml",
		"assets/logo.svg",
		"schemas/orchestrar.schema.json",
		"skills/spec-tdd-workflow/SKILL.md",
		"workflows/spec_tdd_loop.py",
		"sidecars/dashboard/sidecar.json",
		"sidecars/launch.mjs",
		"installed_version.json",
	}
	for _, rel := range wantFiles {
		p := filepath.Join(pluginDir, filepath.FromSlash(rel))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected installed file %s: %v", rel, err)
		}
	}

	verData, err := os.ReadFile(filepath.Join(pluginDir, "installed_version.json"))
	if err != nil {
		t.Fatalf("read installed_version.json: %v", err)
	}
	if !strings.Contains(string(verData), "v2.0.0-test") {
		t.Fatalf("expected version in installed_version.json, got %q", string(verData))
	}

	targetBin := filepath.Join(pluginDir, "bin", "orchestrar")
	info, err := os.Stat(targetBin)
	if err != nil {
		t.Fatalf("stat target bin: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		t.Fatalf("expected executable bit on %s, mode=%v", targetBin, info.Mode())
	}

	linkPath := filepath.Join(binDir, "orchestrar")
	dest, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("readlink %s: %v", linkPath, err)
	}
	if dest != targetBin {
		t.Fatalf("expected symlink %s -> %s, got %s", linkPath, targetBin, dest)
	}
}

func TestInstallPreservesConfigAndSupportsSelfCopy(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	binDir := filepath.Join(tmp, "bin")
	srcBin := filepath.Join(tmp, "src-orchestrar")
	writeDummyBin(t, srcBin, "#!/bin/sh\necho v1\n")

	bundle := sampleBundle()
	if _, err := installer.Install(installer.Options{
		PluginDir:    pluginDir,
		BinDir:       binDir,
		SourceBinary: srcBin,
		Version:      "v1",
		Bundle:       bundle,
	}); err != nil {
		t.Fatalf("initial Install failed: %v", err)
	}

	cfgPath := filepath.Join(pluginDir, "orchestrar.toml")
	customCfg := "# user custom\n[limits]\nmax_file_lines = 400\n"
	if err := os.WriteFile(cfgPath, []byte(customCfg), 0o644); err != nil {
		t.Fatalf("write custom cfg: %v", err)
	}

	installedBin := filepath.Join(pluginDir, "bin", "orchestrar")
	if _, err := installer.Install(installer.Options{
		PluginDir:    pluginDir,
		BinDir:       binDir,
		SourceBinary: installedBin,
		Version:      "v2",
		Bundle:       bundle,
	}); err != nil {
		t.Fatalf("second Install (self-copy) failed: %v", err)
	}

	gotCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read cfg: %v", err)
	}
	if string(gotCfg) != customCfg {
		t.Fatalf("expected custom config preserved, got %q", string(gotCfg))
	}

	if _, err := installer.Install(installer.Options{
		PluginDir:    pluginDir,
		BinDir:       binDir,
		SourceBinary: installedBin,
		Version:      "v3",
		ForceConfig:  true,
		Bundle:       bundle,
	}); err != nil {
		t.Fatalf("force Install failed: %v", err)
	}
	gotCfg, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read cfg after force: %v", err)
	}
	if string(gotCfg) != string(bundle["orchestrar.toml"].Data) {
		t.Fatalf("expected default config restored on ForceConfig, got %q", string(gotCfg))
	}
}

func TestUninstallRemovesPluginDirAndSymlink(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	binDir := filepath.Join(tmp, "bin")
	srcBin := filepath.Join(tmp, "src-orchestrar")
	writeDummyBin(t, srcBin, "#!/bin/sh\necho ok\n")

	if _, err := installer.Install(installer.Options{
		PluginDir:    pluginDir,
		BinDir:       binDir,
		SourceBinary: srcBin,
		Version:      "v2.0.0",
		Bundle:       sampleBundle(),
	}); err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	if err := installer.Uninstall(pluginDir, binDir); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(binDir, "orchestrar")); !os.IsNotExist(err) {
		t.Fatalf("expected symlink removed, got err=%v", err)
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Fatalf("expected pluginDir removed, got err=%v", err)
	}
}
