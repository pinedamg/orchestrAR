package installer

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
)

// Options configures a self-contained orchestrAR plugin installation.
type Options struct {
	PluginDir    string
	BinDir       string
	SourceBinary string
	Version      string
	ForceConfig  bool
	Bundle       fs.FS
}

// Result summarizes the installed plugin paths.
type Result struct {
	PluginDir string
	BinDir    string
	BinPath   string
	LinkPath  string
	Version   string
}

type versionManifest struct {
	Version     string `json:"version"`
	InstalledAt string `json:"installed_at"`
	PluginDir   string `json:"plugin_dir"`
	BinPath     string `json:"bin_path"`
}

// DefaultBinDir returns ~/.local/bin (or %LOCALAPPDATA%\orchestrar on Windows).
func DefaultBinDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "AppData", "Local", "orchestrar")
	}
	return filepath.Join(home, ".local", "bin")
}

// BinaryName returns the platform executable name.
func BinaryName() string {
	if runtime.GOOS == "windows" {
		return "orchestrar.exe"
	}
	return "orchestrar"
}

// Install extracts the embedded plugin bundle, atomically installs the binary,
// records installed_version.json, and links the CLI into BinDir.
func Install(opts Options) (Result, error) {
	if opts.Bundle == nil {
		return Result{}, fmt.Errorf("bundle filesystem is required")
	}
	pluginDir := opts.PluginDir
	if pluginDir == "" {
		pluginDir = config.ResolveInstalledPluginDir()
	}
	binDir := opts.BinDir
	if binDir == "" {
		binDir = DefaultBinDir()
	}
	if pluginDir == "" {
		return Result{}, fmt.Errorf("plugin directory cannot be empty")
	}
	if binDir == "" {
		return Result{}, fmt.Errorf("binary directory cannot be empty")
	}
	srcBin := opts.SourceBinary
	if srcBin == "" {
		exe, err := os.Executable()
		if err != nil {
			return Result{}, fmt.Errorf("resolve executable: %w", err)
		}
		srcBin = exe
	}
	ver := opts.Version
	if ver == "" {
		ver = "v2.0.0-dev"
	}

	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("mkdir plugin dir: %w", err)
	}
	if err := extractBundle(opts.Bundle, pluginDir, opts.ForceConfig); err != nil {
		return Result{}, err
	}

	targetBin := filepath.Join(pluginDir, "bin", BinaryName())
	if err := installBinaryAtomic(srcBin, targetBin); err != nil {
		return Result{}, err
	}

	linkPath, err := linkBinaryAtomic(targetBin, binDir)
	if err != nil {
		return Result{}, err
	}

	meta, err := json.MarshalIndent(versionManifest{
		Version:     ver,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
		PluginDir:   pluginDir,
		BinPath:     targetBin,
	}, "", "  ")
	if err != nil {
		return Result{}, fmt.Errorf("marshal version manifest: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(pluginDir, "installed_version.json"), append(meta, '\n'), 0o644); err != nil {
		return Result{}, err
	}

	return Result{
		PluginDir: pluginDir,
		BinDir:    binDir,
		BinPath:   targetBin,
		LinkPath:  linkPath,
		Version:   ver,
	}, nil
}

// Uninstall removes the CLI symlink and the installed plugin directory.
func Uninstall(pluginDir, binDir string) error {
	if pluginDir == "" {
		pluginDir = config.ResolveInstalledPluginDir()
	}
	if binDir == "" {
		binDir = DefaultBinDir()
	}
	if pluginDir == "" {
		return fmt.Errorf("plugin directory cannot be empty")
	}
	if binDir == "" {
		return fmt.Errorf("binary directory cannot be empty")
	}
	linkPath := filepath.Join(binDir, BinaryName())
	if err := os.Remove(linkPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", linkPath, err)
	}
	if err := os.RemoveAll(pluginDir); err != nil {
		return fmt.Errorf("remove %s: %w", pluginDir, err)
	}
	return nil
}

func extractBundle(bundle fs.FS, pluginDir string, forceConfig bool) error {
	return fs.WalkDir(bundle, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		target := filepath.Join(pluginDir, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if path == "orchestrar.toml" && !forceConfig {
			if _, statErr := os.Stat(target); statErr == nil {
				return nil
			}
		}
		data, err := fs.ReadFile(bundle, path)
		if err != nil {
			return fmt.Errorf("read embedded %s: %w", path, err)
		}
		return writeFileAtomic(target, data, 0o644)
	})
}

func installBinaryAtomic(src, dst string) error {
	if sameFile(src, dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open source binary %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".orchestrar-*")
	if err != nil {
		return fmt.Errorf("create temp binary: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("copy binary: %w", err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp binary: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp binary: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return fmt.Errorf("replace binary %s: %w", dst, err)
	}
	cleanup = false
	return nil
}

func linkBinaryAtomic(targetBin, binDir string) (string, error) {
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir bin dir: %w", err)
	}
	linkPath := filepath.Join(binDir, BinaryName())
	tmpLink := filepath.Join(binDir, fmt.Sprintf(".orchestrar-link-%d", time.Now().UnixNano()))
	_ = os.Remove(tmpLink)
	if err := os.Symlink(targetBin, tmpLink); err != nil {
		if copyErr := installBinaryAtomic(targetBin, linkPath); copyErr != nil {
			return "", fmt.Errorf("link binary %s: %w", linkPath, err)
		}
		return linkPath, nil
	}
	if err := os.Rename(tmpLink, linkPath); err != nil {
		_ = os.Remove(tmpLink)
		return "", fmt.Errorf("activate symlink %s: %w", linkPath, err)
	}
	return linkPath, nil
}

// WriteFileAtomic writes data to dst atomically via temp file + rename.
func WriteFileAtomic(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp %s: %w", dst, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp %s: %w", dst, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp %s: %w", dst, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp %s: %w", dst, err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return fmt.Errorf("rename %s: %w", dst, err)
	}
	cleanup = false
	return nil
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	return WriteFileAtomic(dst, data, perm)
}

func sameFile(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil && absA == absB {
		return true
	}
	fiA, errA := os.Stat(a)
	fiB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fiA, fiB)
}
