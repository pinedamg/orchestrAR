package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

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

// DefaultEventsPath resolves $PLUGIN_DATA/events.jsonl or falls back to ~/.cache/orchestrar/events.jsonl.
func DefaultEventsPath() string {
	if pluginData := os.Getenv("PLUGIN_DATA"); pluginData != "" {
		return filepath.Join(pluginData, eventsFileName)
	}
	if cacheDir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(cacheDir, "orchestrar", eventsFileName)
	}
	return filepath.Join(os.TempDir(), "orchestrar", eventsFileName)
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
