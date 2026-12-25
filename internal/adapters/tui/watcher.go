package tui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fsnotify/fsnotify"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const pollInterval = 1500 * time.Millisecond

// Snapshot holds the latest telemetry, guardrail list, and live policy/TDD state.
type Snapshot struct {
	RepoRoot         string
	DataDir          string
	Entries          []ports.TelemetryEntry
	EnabledHarnesses []string
	Repos            []string
	Folders          []string
	Sessions         []string
	PolicyMode       string
	UnlockRemainingS int64
	TDDStatus        string
	UpdatedAt        time.Time
}

type refreshMsg struct {
	snap Snapshot
}

type fsChangeMsg struct{}

// LoadSnapshot reads incremental telemetry, active repo config, and live state.
func LoadSnapshot(cwd, dataDir string) Snapshot {
	repoRoot := config.ResolveRepoRoot(cwd)
	resolvedData := config.ResolvePluginDataDir(dataDir)
	cfg, _, _ := config.Load(repoRoot)
	rawEntries, _ := telemetry.ReadIncremental(resolvedData)

	entries := make([]ports.TelemetryEntry, 0, len(rawEntries))
	repoSet := map[string]bool{}
	folderSet := map[string]bool{}
	sessionSet := map[string]bool{}
	for _, r := range rawEntries {
		n := app.NormalizeEntry(r)
		entries = append(entries, n)
		if name := shortRepo(n.Repo); name != "-" {
			repoSet[name] = true
		}
		if n.Folder != "" {
			folderSet[n.Folder] = true
		}
		if n.ConversationID != "" {
			sessionSet[n.ConversationID] = true
		}
	}

	snap := Snapshot{
		RepoRoot:         repoRoot,
		DataDir:          resolvedData,
		Entries:          entries,
		EnabledHarnesses: inspect.EnabledHarnessNames(cfg),
		Repos:            sortedKeys(repoSet),
		Folders:          sortedKeys(folderSet),
		Sessions:         sortedKeys(sessionSet),
		PolicyMode:       "normal",
		TDDStatus:        "IDLE",
		UpdatedAt:        time.Now(),
	}

	store := state.NewFileStore(resolvedData)
	if sessions, err := store.ListByRepo(repoRoot); err == nil {
		now := time.Now().Unix()
		win := int64(cfg.TDD.RedWindowSeconds)
		if win <= 0 {
			win = config.DefaultRedWindowSec
		}
		for _, st := range sessions {
			if st.ConversationID == ports.RepoPolicyConvID && st.Policy != nil {
				if st.Policy.Mode != "" {
					snap.PolicyMode = st.Policy.Mode
				}
				if rem := st.Policy.UnlockUntilUnix - now; rem > 0 {
					snap.UnlockRemainingS = rem
				}
				continue
			}
			if st.TDD != nil {
				if rem := win - (now - st.TDD.RedAtUnix); rem > 0 {
					snap.TDDStatus = "RED"
				}
			}
		}
	}
	return snap
}

func startFSWatcher(dataDir string) (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return ch, func() {}
	}
	_ = os.MkdirAll(dataDir, 0o755)
	_ = w.Add(dataDir)
	stateDir := filepath.Join(dataDir, "state")
	if info, statErr := os.Stat(stateDir); statErr == nil && info.IsDir() {
		_ = w.Add(stateDir)
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case _, ok := <-w.Events:
				if !ok {
					return
				}
				select {
				case ch <- struct{}{}:
				default:
				}
			case _, ok := <-w.Errors:
				if !ok {
					return
				}
			}
		}
	}()
	cleanup := func() {
		close(done)
		_ = w.Close()
	}
	return ch, cleanup
}

func waitFSChange(ch chan struct{}) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		<-ch
		return fsChangeMsg{}
	}
}

func tickPoll() tea.Cmd {
	return tea.Tick(pollInterval, func(time.Time) tea.Msg {
		return fsChangeMsg{}
	})
}

func reloadCmd(cwd, dataDir string) tea.Cmd {
	return func() tea.Msg {
		return refreshMsg{snap: LoadSnapshot(cwd, dataDir)}
	}
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func shortRepo(repo string) string {
	if strings.TrimSpace(repo) == "" {
		return "-"
	}
	return filepath.Base(filepath.ToSlash(repo))
}

func shortSession(id string) string {
	s := strings.TrimSpace(id)
	if s == "" {
		return "-"
	}
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
