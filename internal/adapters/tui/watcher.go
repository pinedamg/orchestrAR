package tui

import (
	"os"
	"path/filepath"
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fsnotify/fsnotify"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/sessions"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const (
	pollInterval       = 1500 * time.Millisecond
	fsDebounceInterval = 80 * time.Millisecond
)

// Snapshot holds the latest telemetry, guardrail list, and live policy/TDD state.
type Snapshot struct {
	RepoRoot         string
	DataDir          string
	Entries          []ports.TelemetryEntry
	EnabledHarnesses []string
	Repos            []string
	Providers        []string
	Folders          []string
	Sessions         []string
	SessionNames     map[string]string
	PolicyMode       string
	UnlockRemainingS int64
	TDDStatus        string
	UpdatedAt        time.Time
}

type refreshMsg struct {
	snap Snapshot
}

type fsChangeMsg struct{}

type pollTickMsg struct{}

// LoadSnapshot reads incremental telemetry, active repo config, and live state.
func LoadSnapshot(cwd, dataDir string) Snapshot {
	repoRoot := config.ResolveRepoRoot(cwd)
	resolvedData := config.ResolvePluginDataDir(dataDir)
	cfg, _, _ := config.Load(repoRoot)
	rawEntries, _ := telemetry.ReadIncremental(resolvedData)
	entries := sessions.DefaultResolver().EnrichNormalized(rawEntries)

	repoSet := map[string]bool{}
	providerSet := map[string]bool{}
	folderSet := map[string]bool{}
	sessionSet := map[string]bool{}
	sessionNames := map[string]string{}
	for _, n := range entries {
		if name := app.RepoLabel(n.Repo); name != "unknown" {
			repoSet[name] = true
		}
		if n.Provider != "" {
			providerSet[n.Provider] = true
		}
		if n.Folder != "" {
			folderSet[n.Folder] = true
		}
		if n.ConversationID != "" {
			sessionSet[n.ConversationID] = true
			sessionNames[n.ConversationID] = sessions.DisplayName(n.ConversationID, n.SessionTitle)
		}
	}

	snap := Snapshot{
		RepoRoot:         repoRoot,
		DataDir:          resolvedData,
		Entries:          entries,
		EnabledHarnesses: inspect.EnabledHarnessNames(cfg),
		Repos:            sortedKeys(repoSet),
		Providers:        sortedKeys(providerSet),
		Folders:          sortedKeys(folderSet),
		Sessions:         sortedKeys(sessionSet),
		SessionNames:     sessionNames,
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
		var timer *time.Timer
		var timerCh <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			select {
			case <-done:
				return
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				base := filepath.Base(ev.Name)
				if base == "events.cache.json" || base == "events.cache.json.tmp" {
					continue
				}
				if timer == nil {
					timer = time.NewTimer(fsDebounceInterval)
					timerCh = timer.C
				} else {
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(fsDebounceInterval)
				}
			case <-timerCh:
				timerCh = nil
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
		return pollTickMsg{}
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
