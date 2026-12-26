package stopgate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultVerifyMonorepoNestedGoModule(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(root, "backend", "pkg")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/backend\n\ngo 1.22\n"
	if err := os.WriteFile(filepath.Join(root, "backend", "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "package pkg\n\nfunc Add(a, b int) int { return a + b }\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "math.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	passTest := "package pkg\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "math_test.go"), []byte(passTest), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := DefaultVerify(context.Background(), root, LevelLight, []string{"backend/pkg/math.go"}, nil); err != nil {
		t.Fatalf("expected nested backend/go.mod test to pass, got: %v", err)
	}

	// Failing test inside backend/ must still fail DefaultVerify.
	failTest := "package pkg\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 99 {\n\t\tt.Fatal(\"boom\")\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "math_test.go"), []byte(failTest), 0o644); err != nil {
		t.Fatal(err)
	}
	err := DefaultVerify(context.Background(), root, LevelLight, []string{"backend/pkg/math.go"}, nil)
	if err == nil || !strings.Contains(err.Error(), "go test failed") {
		t.Fatalf("expected go test failed error, got: %v", err)
	}

	// Stray .go file outside any go.mod should be ignored gracefully.
	scriptsDir := filepath.Join(root, "scripts")
	if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scriptsDir, "gen.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := DefaultVerify(context.Background(), root, LevelLight, []string{"scripts/gen.go"}, nil); err != nil {
		t.Fatalf("expected stray .go file without go.mod to be skipped, got: %v", err)
	}
}
