package telemetry

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const (
	defaultMaxFileMB = 10
	bytesPerMB       = 1024 * 1024
	eventsFileName   = "events.jsonl"
)

// JSONLSink appends governance telemetry events to an append-only JSONL file.
type JSONLSink struct {
	mu      sync.Mutex
	path    string
	maxSize int64
}

// EventsPath resolves the events.jsonl path for the given data directory override.
func EventsPath(dataDir string) string {
	return filepath.Join(config.ResolvePluginDataDir(dataDir), eventsFileName)
}

// DefaultEventsPath resolves $PLUGIN_DATA/events.jsonl using the unified data-dir resolver.
func DefaultEventsPath() string {
	return EventsPath("")
}

// NewJSONLSink creates a JSONLSink targeting path with size-based rotation.
func NewJSONLSink(path string, maxFileMB int) *JSONLSink {
	if path == "" {
		path = DefaultEventsPath()
	}
	if maxFileMB <= 0 {
		maxFileMB = defaultMaxFileMB
	}
	return &JSONLSink{
		path:    path,
		maxSize: int64(maxFileMB) * bytesPerMB,
	}
}

// Record serializes entry as one JSON line and appends it to the sink file.
func (s *JSONLSink) Record(entry ports.TelemetryEntry) error {
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	if info, statErr := os.Stat(s.path); statErr == nil && info.Size() >= s.maxSize {
		_ = os.Rename(s.path, s.path+".1")
	}

	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = f.Write(line)
	return err
}

// ReadEvents reads JSONL telemetry entries from path, skipping malformed lines
// and returning an empty slice if the file does not exist yet.
func ReadEvents(path string) ([]ports.TelemetryEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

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
