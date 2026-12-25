package domain

import (
	"strings"
	"testing"
)

func TestSanitizeCommand(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantSub string
		forbid  string
	}{
		{
			name:    "api key env",
			input:   "API_KEY=secret123 go test ./...",
			wantSub: "API_KEY=[REDACTED]",
			forbid:  "secret123",
		},
		{
			name:    "github token env",
			input:   "GITHUB_TOKEN=ghp_abc123def git push",
			wantSub: "GITHUB_TOKEN=[REDACTED]",
			forbid:  "ghp_abc123def",
		},
		{
			name:    "password env",
			input:   "PASSWORD=supersecret psql db",
			wantSub: "PASSWORD=[REDACTED]",
			forbid:  "supersecret",
		},
		{
			name:    "token flag space",
			input:   "curl --token mytok123 https://example.com",
			wantSub: "--token [REDACTED]",
			forbid:  "mytok123",
		},
		{
			name:    "api key flag equals",
			input:   "cli --api-key=key987 run",
			wantSub: "--api-key=[REDACTED]",
			forbid:  "key987",
		},
		{
			name:    "bearer header",
			input:   "curl -H 'Authorization: Bearer eyJhbGciOiJIUzI1NiJ9' https://api.test",
			wantSub: "Bearer [REDACTED]",
			forbid:  "eyJhbGciOiJIUzI1NiJ9",
		},
		{
			name:    "url credentials",
			input:   "git clone https://user:pass@example.com/repo.git",
			wantSub: "https://[REDACTED]@example.com/repo.git",
			forbid:  "user:pass",
		},
		{
			name:    "normal command preserved",
			input:   "go test -count=1 ./...",
			wantSub: "go test -count=1 ./...",
			forbid:  "[REDACTED]",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeCommand(tc.input)
			if !strings.Contains(got, tc.wantSub) {
				t.Fatalf("SanitizeCommand(%q) = %q, want substring %q", tc.input, got, tc.wantSub)
			}
			if tc.forbid != "" && strings.Contains(got, tc.forbid) {
				t.Fatalf("SanitizeCommand(%q) = %q, must not contain %q", tc.input, got, tc.forbid)
			}
		})
	}

	// Collapses whitespace/newlines and truncates >160 chars.
	longCmd := "echo " + strings.Repeat("a", 200) + "\nnext"
	gotLong := SanitizeCommand(longCmd)
	if strings.Contains(gotLong, "\n") {
		t.Fatalf("expected newlines collapsed, got %q", gotLong)
	}
	if len(gotLong) > 160 {
		t.Fatalf("expected max length 160, got %d (%q)", len(gotLong), gotLong)
	}
}

func TestShortHash(t *testing.T) {
	if got := ShortHash(""); got != "" {
		t.Fatalf("ShortHash empty = %q, want empty", got)
	}
	h1 := ShortHash("package domain\n")
	h2 := ShortHash("package domain\n")
	if h1 != h2 {
		t.Fatalf("ShortHash not deterministic: %q != %q", h1, h2)
	}
	if len(h1) != 12 {
		t.Fatalf("ShortHash len = %d, want 12 (%q)", len(h1), h1)
	}
	for _, r := range h1 {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			t.Fatalf("ShortHash contains non-lowercase-hex char %q in %q", r, h1)
		}
	}
}

func TestDeriveRepoFolderTarget(t *testing.T) {
	repo, folder, rel := DeriveRepoFolderTarget("/work/orchestrAR", "/work/orchestrAR", "internal/core/app/dispatcher.go")
	if repo != "/work/orchestrAR" || folder != "internal/core/app" || rel != "internal/core/app/dispatcher.go" {
		t.Fatalf("nested file got (%q, %q, %q)", repo, folder, rel)
	}

	repo, folder, rel = DeriveRepoFolderTarget("/work/orchestrAR", "/work/orchestrAR", "README.md")
	if repo != "/work/orchestrAR" || folder != "." || rel != "README.md" {
		t.Fatalf("root file got (%q, %q, %q)", repo, folder, rel)
	}

	repo, folder, rel = DeriveRepoFolderTarget("/work/orchestrAR", "/work/orchestrAR/cmd/orchestrar", "")
	if repo != "/work/orchestrAR" || folder != "cmd/orchestrar" || rel != "" {
		t.Fatalf("command cwd got (%q, %q, %q)", repo, folder, rel)
	}

	repo, folder, rel = DeriveRepoFolderTarget("", "/tmp/repo", "")
	if repo != "/tmp/repo" || folder != "." || rel != "" {
		t.Fatalf("fallback cwd got (%q, %q, %q)", repo, folder, rel)
	}
}
