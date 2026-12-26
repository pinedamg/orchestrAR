package harnesses

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	suppressionPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bt\.Skip(?:f|Now)?\s*\(`),
		regexp.MustCompile(`\b(?:it|test|describe|context|suite|xit|xdescribe)\.(?:skip|only)\s*\(`),
		regexp.MustCompile(`@pytest\.mark\.(?:skip|xfail)\b`),
		regexp.MustCompile(`//\s*nolint\b`),
		regexp.MustCompile(`#\s*noqa\b`),
		regexp.MustCompile(`#\s*type:\s*ignore\b`),
		regexp.MustCompile(`\beslint-disable\b`),
		regexp.MustCompile(`@ts-(?:ignore|expect-error)\b`),
	}

	assertionPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bt\.(?:Fatal|Fatalf|Error|Errorf|Fail|FailNow)\s*\(`),
		regexp.MustCompile(`\b(?:require|assert)\.[A-Za-z]+\s*\(`),
		regexp.MustCompile(`\bself\.assert[A-Za-z]*\s*\(`),
		regexp.MustCompile(`(?m)^\s*assert\s+`),
		regexp.MustCompile(`\bexpect\s*\(`),
		regexp.MustCompile(`\bassert_[a-z_]+\b`),
	}
)

func isProtectedConfigPath(relPath string, protected []string) bool {
	norm := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(relPath), "./"))
	for _, pat := range protected {
		p := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(pat)), "./"))
		if p == "" {
			continue
		}
		if norm == p || matchLayerPath(norm, p) {
			return true
		}
	}
	return false
}

func countSuppressions(content string) int {
	total := 0
	for _, re := range suppressionPatterns {
		total += len(re.FindAllStringIndex(content, -1))
	}
	return total
}

func countAssertions(content string) int {
	total := 0
	for _, re := range assertionPatterns {
		total += len(re.FindAllStringIndex(content, -1))
	}
	return total
}
