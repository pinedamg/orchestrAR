package telemetry

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const cacheFileName = "events.cache.json"

type eventsCache struct {
	FileSize int64                  `json:"file_size"`
	FirstTS  string                 `json:"first_ts"`
	Entries  []ports.TelemetryEntry `json:"entries"`
}

// CachePath returns the incremental cursor cache path inside PLUGIN_DATA.
func CachePath(dataDir string) string {
	return filepath.Join(config.ResolvePluginDataDir(dataDir), cacheFileName)
}

// ReadIncremental reads events.jsonl using a byte-offset cursor cache so repeated
// CLI/TUI/Web reads only parse newly appended lines.
func ReadIncremental(dataDir string) ([]ports.TelemetryEntry, error) {
	path := EventsPath(dataDir)
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		return nil, nil
	}

	firstTS := peekFirstTS(path)
	cacheFile := CachePath(dataDir)
	if cached, ok := loadCache(cacheFile); ok && cached.FirstTS == firstTS {
		if size == cached.FileSize {
			return cached.Entries, nil
		}
		if size > cached.FileSize {
			delta, dErr := readFromOffset(path, cached.FileSize)
			if dErr == nil {
				merged := append(cached.Entries, delta...)
				_ = saveCache(cacheFile, eventsCache{
					FileSize: size,
					FirstTS:  firstTS,
					Entries:  merged,
				})
				return merged, nil
			}
		}
	}

	entries, err := ReadEvents(path)
	if err != nil {
		return nil, err
	}
	_ = saveCache(cacheFile, eventsCache{
		FileSize: size,
		FirstTS:  firstTS,
		Entries:  entries,
	})
	return entries, nil
}

// CompactRotated compresses events.jsonl.1 into a timestamped .jsonl.gz archive
// and removes the uncompressed rotated file.
func CompactRotated(dataDir string) (string, error) {
	rotated := EventsPath(dataDir) + ".1"
	if _, err := os.Stat(rotated); err != nil {
		return "", err
	}
	dir := filepath.Dir(rotated)
	archive := filepath.Join(dir, fmt.Sprintf("events-%s.jsonl.gz", time.Now().UTC().Format("20060102-150405")))

	src, err := os.Open(rotated)
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()

	dst, err := os.Create(archive)
	if err != nil {
		return "", err
	}
	gw := gzip.NewWriter(dst)
	if _, err := io.Copy(gw, src); err != nil {
		_ = gw.Close()
		_ = dst.Close()
		_ = os.Remove(archive)
		return "", err
	}
	if err := gw.Close(); err != nil {
		_ = dst.Close()
		_ = os.Remove(archive)
		return "", err
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(archive)
		return "", err
	}
	_ = os.Remove(rotated)
	return archive, nil
}

func peekFirstTS(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	if !scanner.Scan() {
		return ""
	}
	var head struct {
		TS string `json:"ts"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &head); err != nil {
		return ""
	}
	return head.TS
}

func readFromOffset(path string, offset int64) ([]ports.TelemetryEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	var out []ports.TelemetryEntry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry ports.TelemetryEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		out = append(out, entry)
	}
	return out, scanner.Err()
}

func loadCache(path string) (eventsCache, bool) {
	var c eventsCache
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, false
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, false
	}
	return c, true
}

func saveCache(path string, c eventsCache) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
