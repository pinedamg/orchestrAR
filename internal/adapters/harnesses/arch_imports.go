package harnesses

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reGoImportLine  = regexp.MustCompile(`^(?:[A-Za-z0-9_.]+\s+)?"([^"]+)"`)
	rePyFromImport  = regexp.MustCompile(`^from\s+([A-Za-z0-9_.]+)\s+import\b`)
	rePyImport      = regexp.MustCompile(`^import\s+([A-Za-z0-9_.,\s]+)`)
	reJSFromRequire = regexp.MustCompile(`(?:from\s+|require\s*\()\s*["']([^"']+)["']`)
	reRubyRequire   = regexp.MustCompile(`^require(?:_relative)?\s*\(?\s*["']([^"']+)["']`)
)

func extractImports(filePath, content string) []string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".go":
		return extractGoImports(content)
	case ".py", ".pyi":
		return extractPythonImports(content)
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return extractJSImports(content)
	case ".rb", ".rake":
		return extractRubyImports(content)
	default:
		return nil
	}
}

func extractGoImports(content string) []string {
	var imports []string
	inBlock := false
	for _, raw := range strings.Split(content, "\n") {
		line := stripLineComment(raw, "//")
		if line == "" {
			continue
		}
		if inBlock {
			if strings.HasPrefix(line, ")") {
				inBlock = false
				continue
			}
			if m := reGoImportLine.FindStringSubmatch(line); len(m) == 2 {
				imports = append(imports, m[1])
			}
			continue
		}
		if strings.HasPrefix(line, "import ") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "import "))
			if strings.HasPrefix(rest, "(") {
				inBlock = !strings.Contains(rest, ")")
				inner := strings.TrimSpace(strings.TrimPrefix(rest, "("))
				inner = strings.TrimSpace(strings.TrimSuffix(inner, ")"))
				if m := reGoImportLine.FindStringSubmatch(inner); len(m) == 2 {
					imports = append(imports, m[1])
				}
				continue
			}
			if m := reGoImportLine.FindStringSubmatch(rest); len(m) == 2 {
				imports = append(imports, m[1])
			}
		}
	}
	return imports
}

func extractPythonImports(content string) []string {
	var imports []string
	for _, raw := range strings.Split(content, "\n") {
		line := stripLineComment(raw, "#")
		if line == "" {
			continue
		}
		if m := rePyFromImport.FindStringSubmatch(line); len(m) == 2 {
			imports = append(imports, m[1])
			continue
		}
		if m := rePyImport.FindStringSubmatch(line); len(m) == 2 {
			for _, part := range strings.Split(m[1], ",") {
				mod := strings.TrimSpace(part)
				if idx := strings.Index(mod, " as "); idx >= 0 {
					mod = strings.TrimSpace(mod[:idx])
				}
				if mod != "" {
					imports = append(imports, mod)
				}
			}
		}
	}
	return imports
}

func extractJSImports(content string) []string {
	var imports []string
	for _, raw := range strings.Split(content, "\n") {
		line := stripLineComment(raw, "//")
		if line == "" {
			continue
		}
		for _, m := range reJSFromRequire.FindAllStringSubmatch(line, -1) {
			if len(m) == 2 {
				imports = append(imports, m[1])
			}
		}
	}
	return imports
}

func extractRubyImports(content string) []string {
	var imports []string
	for _, raw := range strings.Split(content, "\n") {
		line := stripLineComment(raw, "#")
		if line == "" {
			continue
		}
		if m := reRubyRequire.FindStringSubmatch(line); len(m) == 2 {
			imports = append(imports, m[1])
		}
	}
	return imports
}

func stripLineComment(raw, marker string) string {
	line := strings.TrimSpace(raw)
	if line == "" || strings.HasPrefix(line, marker) {
		return ""
	}
	if idx := strings.Index(line, " "+marker); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	return line
}
