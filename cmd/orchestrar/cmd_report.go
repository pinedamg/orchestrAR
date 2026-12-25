package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/report"
)

func cmdReport(args []string, dataDir string, stdout, stderr io.Writer) int {
	var convID, transcriptPath, htmlPath, artifactPath string
	var includeQuota, writeArtifact bool

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--conversation" && i+1 < len(args):
			convID = args[i+1]
			i++
		case strings.HasPrefix(a, "--conversation="):
			convID = strings.TrimPrefix(a, "--conversation=")
		case a == "--transcript" && i+1 < len(args):
			transcriptPath = args[i+1]
			i++
		case strings.HasPrefix(a, "--transcript="):
			transcriptPath = strings.TrimPrefix(a, "--transcript=")
		case a == "--html" && i+1 < len(args):
			htmlPath = args[i+1]
			i++
		case strings.HasPrefix(a, "--html="):
			htmlPath = strings.TrimPrefix(a, "--html=")
		case a == "--artifact":
			writeArtifact = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				artifactPath = args[i+1]
				i++
			}
		case strings.HasPrefix(a, "--artifact="):
			writeArtifact = true
			artifactPath = strings.TrimPrefix(a, "--artifact=")
		case a == "--quota":
			includeQuota = true
		default:
			_, _ = fmt.Fprintf(stderr, "unknown report flag %q\n", a)
			return 1
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}

	rep, err := report.BuildReport(cwd, dataDir, convID, transcriptPath, includeQuota)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "report: %v\n", err)
		return 1
	}

	if htmlPath == "-" {
		if err := report.RenderHTML(stdout, rep); err != nil {
			_, _ = fmt.Fprintf(stderr, "render html: %v\n", err)
			return 1
		}
		return 0
	}

	if err := report.RenderMarkdown(stdout, rep); err != nil {
		_, _ = fmt.Fprintf(stderr, "render markdown: %v\n", err)
		return 1
	}

	if htmlPath != "" {
		var buf bytes.Buffer
		if err := report.RenderHTML(&buf, rep); err != nil {
			_, _ = fmt.Fprintf(stderr, "render html: %v\n", err)
			return 1
		}
		if err := writeFileAtomic(htmlPath, buf.Bytes()); err != nil {
			_, _ = fmt.Fprintf(stderr, "write html %s: %v\n", htmlPath, err)
			return 1
		}
		_, _ = fmt.Fprintf(stderr, "wrote HTML report: %s\n", htmlPath)
	}
	if writeArtifact {
		var buf bytes.Buffer
		if err := report.RenderArtifactMarkdown(&buf, cwd, dataDir, convID, rep); err != nil {
			_, _ = fmt.Fprintf(stderr, "render artifact: %v\n", err)
			return 1
		}
		rawTarget := artifactPath
		if rawTarget == "" {
			rawTarget = os.Getenv("ARTIFACT_DIR")
		}
		target := report.ResolveArtifactPath(rawTarget, transcriptPath)
		if err := writeFileAtomic(target, buf.Bytes()); err != nil {
			_, _ = fmt.Fprintf(stderr, "write artifact %s: %v\n", target, err)
			return 1
		}
		_, _ = fmt.Fprintf(stderr, "wrote governance artifact: %s\n", target)
	}
	return 0
}

func writeFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".report-*")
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
	return os.Rename(tmpName, target)
}
