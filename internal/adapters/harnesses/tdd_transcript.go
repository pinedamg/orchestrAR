package harnesses

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

type transcriptOutcome int

const (
	outcomeNotFound transcriptOutcome = iota
	outcomePassed
	outcomeFailed
	outcomeInfraError
)

const transcriptTailBytes int64 = 256 * 1024

type transcriptLine struct {
	StepIndex int    `json:"step_index"`
	Status    string `json:"status"`
	ExitCode  *int   `json:"exit_code"`
	Error     string `json:"error"`
	Content   string `json:"content"`
}

func lookupTranscriptOutcome(transcriptPath string, stepIdx int) (transcriptOutcome, string) {
	if strings.TrimSpace(transcriptPath) == "" || stepIdx <= 0 {
		return outcomeNotFound, ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return outcomeNotFound, ""
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return outcomeNotFound, ""
	}

	offset := info.Size() - transcriptTailBytes
	if offset < 0 {
		offset = 0
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return outcomeNotFound, ""
		}
	}
	raw, err := io.ReadAll(f)
	if err != nil || len(raw) == 0 {
		return outcomeNotFound, ""
	}
	if offset > 0 {
		if idx := bytes.IndexByte(raw, '\n'); idx >= 0 {
			raw = raw[idx+1:]
		} else {
			return outcomeNotFound, ""
		}
	}

	lines := bytes.Split(raw, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 {
			continue
		}
		var rec transcriptLine
		if err := json.Unmarshal(line, &rec); err != nil {
			continue
		}
		if rec.StepIndex != stepIdx {
			continue
		}
		return classifyTranscriptLine(rec)
	}
	return outcomeNotFound, ""
}

func classifyTranscriptLine(rec transcriptLine) (transcriptOutcome, string) {
	if rec.ExitCode != nil {
		code := *rec.ExitCode
		if code == 0 {
			return outcomePassed, ""
		}
		if code == 126 || code == 127 {
			return outcomeInfraError, ""
		}
		return outcomeFailed, fmt.Sprintf("exit status %d", code)
	}
	if strings.EqualFold(rec.Status, "ERROR") || strings.TrimSpace(rec.Error) != "" {
		if isShellInfraError(rec.Error) {
			return outcomeInfraError, ""
		}
		msg := strings.TrimSpace(rec.Error)
		if msg == "" {
			msg = "command error"
		}
		return outcomeFailed, msg
	}
	return outcomePassed, ""
}

var shellInfraErrorMarkers = []string{
	"exit status 127",
	"exit status 126",
	"command not found",
	"executable file not found",
}

func isShellInfraError(toolErr string) bool {
	low := strings.ToLower(toolErr)
	for _, marker := range shellInfraErrorMarkers {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}
