package antigravity

import (
	"encoding/json"
	"fmt"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// SessionStartPayload mirrors Antigravity hooks.md SessionStart stdin contract.
type SessionStartPayload struct {
	ConversationID        string   `json:"conversationId"`
	WorkspacePaths        []string `json:"workspacePaths"`
	TranscriptPath        string   `json:"transcriptPath"`
	ArtifactDirectoryPath string   `json:"artifactDirectoryPath"`
	ModelName             string   `json:"modelName"`
	HookEventName         string   `json:"hookEventName"`
	CWD                   string   `json:"cwd"`
}

func resolveCWD(cwd string, workspacePaths []string) string {
	if cwd != "" {
		return cwd
	}
	if len(workspacePaths) > 0 {
		return workspacePaths[0]
	}
	return ""
}

// ParseSessionStart decodes raw stdin JSON into a normalized session_start Event.
func ParseSessionStart(raw []byte) (domain.Event, error) {
	var p SessionStartPayload
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return domain.Event{}, fmt.Errorf("decode session-start payload: %w", err)
		}
	}
	meta := hookio.EventMeta{
		CWD:            resolveCWD(p.CWD, p.WorkspacePaths),
		ConversationID: p.ConversationID,
		Provider:       "antigravity",
		TranscriptPath: p.TranscriptPath,
		ArtifactDir:    p.ArtifactDirectoryPath,
		ModelName:      p.ModelName,
	}
	return hookio.NewSessionStartEvent(meta), nil
}
