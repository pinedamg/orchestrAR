package antigravity

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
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

// ParseSessionStart decodes raw stdin JSON into a normalized session_start Event.
func ParseSessionStart(raw []byte) (domain.Event, error) {
	var p SessionStartPayload
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return domain.Event{}, fmt.Errorf("decode session-start payload: %w", err)
		}
	}
	cwd := p.CWD
	if cwd == "" && len(p.WorkspacePaths) > 0 {
		cwd = p.WorkspacePaths[0]
	}
	return domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Kind:            domain.EventSessionStart,
		Mode:            domain.ModeHook,
		RepoRoot:        config.ResolveRepoRoot(cwd),
		CWD:             cwd,
		ConversationID:  p.ConversationID,
		TranscriptPath:  p.TranscriptPath,
		ArtifactDir:     p.ArtifactDirectoryPath,
		ModelName:       p.ModelName,
	}, nil
}

func detectEnvBypass() string {
	if os.Getenv("SKIP_TDD_RED_LOCK") == "1" {
		return "SKIP_TDD_RED_LOCK"
	}
	if os.Getenv("ORCHESTRAR_SKIP_SPEC") == "1" {
		return "ORCHESTRAR_SKIP_SPEC"
	}
	return ""
}
