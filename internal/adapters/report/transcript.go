package report

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
)

// ModelUsage holds aggregated native token metrics for a single model.
type ModelUsage struct {
	Model           string
	Turns           int
	InputTokens     int64
	CacheReadTokens int64
	OutputTokens    int64
	TotalTokens     int64
}

// TranscriptSummary holds aggregated token metrics from Antigravity's transcript.jsonl.
type TranscriptSummary struct {
	Path            string
	ConversationID  string
	TotalSteps      int
	ModelTurns      int
	InputTokens     int64
	CacheReadTokens int64
	OutputTokens    int64
	TotalTokens     int64
	CacheHitPct     float64
	Models          []ModelUsage
}

type rawTranscriptEntry struct {
	Type            string `json:"type"`
	Model           string `json:"model"`
	InputTokens     int64  `json:"input_tokens"`
	CacheReadTokens int64  `json:"cache_read_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
}

// ParseTranscript streams transcript.jsonl safely (no 64KB line limit) and aggregates token spend.
func ParseTranscript(path string) (TranscriptSummary, error) {
	summary := TranscriptSummary{Path: path, ConversationID: inferConversationID(path)}
	f, err := os.Open(path)
	if err != nil {
		return summary, err
	}
	defer func() { _ = f.Close() }()

	byModel := map[string]*ModelUsage{}
	reader := bufio.NewReaderSize(f, 64*1024)
	for {
		raw, readErr := reader.ReadBytes('\n')
		line := bytes.TrimSpace(raw)
		if len(line) > 0 {
			var rec rawTranscriptEntry
			if json.Unmarshal(line, &rec) == nil {
				summary.TotalSteps++
				if rec.Type == "PLANNER_RESPONSE" || rec.InputTokens > 0 || rec.OutputTokens > 0 || rec.CacheReadTokens > 0 {
					summary.ModelTurns++
					summary.InputTokens += rec.InputTokens
					summary.CacheReadTokens += rec.CacheReadTokens
					summary.OutputTokens += rec.OutputTokens

					model := strings.TrimSpace(rec.Model)
					if model == "" {
						model = "unknown"
					}
					mu, ok := byModel[model]
					if !ok {
						mu = &ModelUsage{Model: model}
						byModel[model] = mu
					}
					mu.Turns++
					mu.InputTokens += rec.InputTokens
					mu.CacheReadTokens += rec.CacheReadTokens
					mu.OutputTokens += rec.OutputTokens
					mu.TotalTokens += rec.InputTokens + rec.CacheReadTokens + rec.OutputTokens
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return summary, readErr
		}
	}

	summary.TotalTokens = summary.InputTokens + summary.CacheReadTokens + summary.OutputTokens
	denom := summary.InputTokens + summary.CacheReadTokens
	if denom > 0 {
		summary.CacheHitPct = float64(summary.CacheReadTokens) / float64(denom) * 100.0
	}

	models := make([]ModelUsage, 0, len(byModel))
	for _, m := range byModel {
		models = append(models, *m)
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].TotalTokens != models[j].TotalTokens {
			return models[i].TotalTokens > models[j].TotalTokens
		}
		return models[i].Model < models[j].Model
	})
	summary.Models = models
	return summary, nil
}

// ResolveTranscriptPath resolves explicit, conversation-matched, or most-recent Antigravity transcript.jsonl.
func ResolveTranscriptPath(cwd, dataDir, convID, explicitPath string) (string, string) {
	if p := strings.TrimSpace(explicitPath); p != "" {
		if convID == "" {
			convID = inferConversationID(p)
		}
		return p, convID
	}

	if convID == "" {
		convID = latestConversationFromEvents(cwd, dataDir)
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", convID
	}

	surfaces := []string{"antigravity-cli", "antigravity", "antigravity-ide"}
	if convID != "" {
		for _, s := range surfaces {
			cand := filepath.Join(home, ".gemini", s, "brain", convID, ".system_generated", "logs", "transcript.jsonl")
			if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() {
				return cand, convID
			}
		}
	}

	var bestPath string
	var bestTime time.Time
	for _, s := range surfaces {
		pattern := filepath.Join(home, ".gemini", s, "brain", "*", ".system_generated", "logs", "transcript.jsonl")
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			if info, statErr := os.Stat(m); statErr == nil && !info.IsDir() {
				if info.ModTime().After(bestTime) {
					bestTime = info.ModTime()
					bestPath = m
				}
			}
		}
	}
	if bestPath != "" && convID == "" {
		convID = inferConversationID(bestPath)
	}
	return bestPath, convID
}

func latestConversationFromEvents(cwd, dataDir string) string {
	events, err := telemetry.ReadEvents(telemetry.EventsPath(dataDir))
	if err != nil || len(events) == 0 {
		return ""
	}
	repoRoot := config.ResolveRepoRoot(cwd)
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].ConversationID != "" && events[i].Repo == repoRoot {
			return events[i].ConversationID
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].ConversationID != "" {
			return events[i].ConversationID
		}
	}
	return ""
}

func inferConversationID(transcriptPath string) string {
	parts := strings.Split(filepath.ToSlash(transcriptPath), "/")
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "brain" && parts[i+1] != "" {
			return parts[i+1]
		}
	}
	return ""
}
