package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const (
	stateSubdir = "state"
	defaultConv = "default"
	hashPrefix  = 12
)

// FileStore implements ports.StateStore using atomic JSON files under <plugin_data>/state/.
type FileStore struct {
	dir string
}

// NewFileStore creates a FileStore rooted under dataDir (resolved via ResolvePluginDataDir).
func NewFileStore(dataDir string) *FileStore {
	base := config.ResolvePluginDataDir(dataDir)
	return &FileStore{dir: filepath.Join(base, stateSubdir)}
}

// Dir returns the directory containing state JSON files.
func (s *FileStore) Dir() string {
	return s.dir
}

func (s *FileStore) filePath(repoRoot, convID string) string {
	if convID == "" {
		convID = defaultConv
	}
	repoKey := shortHash(normalizeKey(repoRoot))
	convKey := shortHash(convID)
	return filepath.Join(s.dir, repoKey+"_"+convKey+".json")
}

// Load reads SessionState for (repoRoot, convID), returning an empty initialized state if absent.
func (s *FileStore) Load(repoRoot, convID string) (ports.SessionState, error) {
	if convID == "" {
		convID = defaultConv
	}
	normRepo := normalizeKey(repoRoot)
	p := s.filePath(normRepo, convID)
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return ports.SessionState{RepoRoot: normRepo, ConversationID: convID}, nil
		}
		return ports.SessionState{}, err
	}
	var st ports.SessionState
	if err := json.Unmarshal(raw, &st); err != nil {
		return ports.SessionState{RepoRoot: normRepo, ConversationID: convID}, nil
	}
	if st.RepoRoot == "" {
		st.RepoRoot = normRepo
	}
	if st.ConversationID == "" {
		st.ConversationID = convID
	}
	return st, nil
}

// Save atomically persists st via temp file + rename.
func (s *FileStore) Save(st ports.SessionState) error {
	if st.ConversationID == "" {
		st.ConversationID = defaultConv
	}
	st.RepoRoot = normalizeKey(st.RepoRoot)
	st.UpdatedAtUnix = time.Now().Unix()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(s.dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, s.filePath(st.RepoRoot, st.ConversationID))
}

// ListByRepo returns all stored SessionState records matching repoRoot, newest first.
func (s *FileStore) ListByRepo(repoRoot string) ([]ports.SessionState, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	normRepo := normalizeKey(repoRoot)
	prefix := shortHash(normRepo) + "_"
	var out []ports.SessionState
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if readErr != nil {
			continue
		}
		var st ports.SessionState
		if json.Unmarshal(raw, &st) == nil {
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAtUnix > out[j].UpdatedAtUnix
	})
	return out, nil
}

func normalizeKey(repoRoot string) string {
	if repoRoot == "" {
		return ""
	}
	if abs, err := filepath.Abs(repoRoot); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(repoRoot)
}

func shortHash(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])[:hashPrefix]
}
