package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompilerSyncAndPrune(t *testing.T) {
	root := t.TempDir()
	c := NewCompiler()

	avail := c.Available()
	if len(avail) != 3 {
		t.Fatalf("expected 3 embedded rules, got %v", avail)
	}

	written, err := c.Sync(root, []string{"code-as-recipe", "solid-dry-kiss"})
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if len(written) != 2 {
		t.Fatalf("expected 2 written files, got %d", len(written))
	}

	data, err := os.ReadFile(filepath.Join(root, ".agents", "rules", "orchestrar-code-as-recipe.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "trigger: model_decision") {
		t.Fatalf("expected verified snake_case frontmatter, got %q", string(data))
	}

	// Re-sync with only one rule removes the disabled one.
	if _, err := c.Sync(root, []string{"researcher-strict"}); err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".agents", "rules", "orchestrar-code-as-recipe.md")); !os.IsNotExist(err) {
		t.Fatal("expected disabled rule file to be pruned")
	}
}
