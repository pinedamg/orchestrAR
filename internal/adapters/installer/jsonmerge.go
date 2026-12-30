package installer

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// MergeManagedHooks idempotently merges desired orchestrAR hook groups into a
// JSON config file while preserving all unrelated top-level keys and user hooks.
// Existing files are backed up atomically to <path>.bak before modification.
func MergeManagedHooks(path string, desired map[string][]map[string]any, topLevelDefaults map[string]any) (string, error) {
	doc, orig, existed, perm, err := readJSONObject(path)
	if err != nil {
		return "", err
	}

	hooksMap, err := validateAndGetHooksMap(path, doc)
	if err != nil {
		return "", err
	}

	backupPath, err := writeBackupIfMissing(path, orig, existed)
	if err != nil {
		return "", err
	}

	for k, v := range topLevelDefaults {
		if _, exists := doc[k]; !exists {
			doc[k] = v
		}
	}

	for event, groups := range hooksMap {
		if list, ok := groups.([]any); ok {
			cleaned, _ := stripManagedGroups(list)
			if len(cleaned) == 0 {
				delete(hooksMap, event)
			} else {
				hooksMap[event] = cleaned
			}
		}
	}

	for event, newGroups := range desired {
		existing, _ := hooksMap[event].([]any)
		for _, g := range newGroups {
			existing = append(existing, g)
		}
		if len(existing) > 0 {
			hooksMap[event] = existing
		}
	}
	doc["hooks"] = hooksMap

	if err := writeJSONAtomic(path, doc, perm); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

// RemoveManagedHooks removes only orchestrAR-managed hook items from path,
// preserving all user hooks and unrelated keys. Returns (false, "", nil) if
// the file does not exist or contains no orchestrAR-managed hooks.
func RemoveManagedHooks(path string) (bool, string, error) {
	doc, orig, existed, perm, err := readJSONObject(path)
	if err != nil || !existed {
		return false, "", err
	}

	rawHooks, ok := doc["hooks"]
	if !ok || rawHooks == nil {
		return false, "", nil
	}
	hooksMap, ok := rawHooks.(map[string]any)
	if !ok {
		return false, "", fmt.Errorf("%s: \"hooks\" must be a JSON object", path)
	}

	removedAny := false
	for event, val := range hooksMap {
		if val == nil {
			continue
		}
		list, ok := val.([]any)
		if !ok {
			return false, "", fmt.Errorf("%s: hooks.%s must be a JSON array", path, event)
		}
		cleaned, changed := stripManagedGroups(list)
		if !changed {
			continue
		}
		removedAny = true
		if len(cleaned) == 0 {
			delete(hooksMap, event)
		} else {
			hooksMap[event] = cleaned
		}
	}
	if !removedAny {
		return false, "", nil
	}

	backupPath, err := writeBackupIfMissing(path, orig, true)
	if err != nil {
		return false, "", err
	}
	if len(hooksMap) == 0 {
		delete(doc, "hooks")
	} else {
		doc["hooks"] = hooksMap
	}
	if err := writeJSONAtomic(path, doc, perm); err != nil {
		return false, backupPath, err
	}
	return true, backupPath, nil
}

func writeBackupIfMissing(path string, orig []byte, existed bool) (string, error) {
	if !existed {
		return "", nil
	}
	backupPath := path + ".bak"
	if _, err := os.Stat(backupPath); err == nil {
		return backupPath, nil
	}
	if err := writeFileAtomic(backupPath, orig, 0o600); err != nil {
		return "", fmt.Errorf("write backup %s: %w", backupPath, err)
	}
	return backupPath, nil
}

func readJSONObject(path string) (map[string]any, []byte, bool, os.FileMode, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{}, nil, false, 0o644, nil
		}
		return nil, nil, false, 0o644, fmt.Errorf("read %s: %w", path, err)
	}
	perm := os.FileMode(0o644)
	if info, statErr := os.Stat(path); statErr == nil {
		perm = info.Mode().Perm()
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, nil, true, perm, fmt.Errorf("malformed JSON in %s: %w", path, err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, data, true, perm, nil
}

func writeJSONAtomic(path string, doc map[string]any, perm os.FileMode) error {
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal JSON for %s: %w", path, err)
	}
	return writeFileAtomic(path, append(out, '\n'), perm)
}

func validateAndGetHooksMap(path string, doc map[string]any) (map[string]any, error) {
	raw, exists := doc["hooks"]
	if !exists || raw == nil {
		m := map[string]any{}
		doc["hooks"] = m
		return m, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: \"hooks\" must be a JSON object", path)
	}
	for event, val := range m {
		if val == nil {
			continue
		}
		if _, ok := val.([]any); !ok {
			return nil, fmt.Errorf("%s: hooks.%s must be a JSON array", path, event)
		}
	}
	return m, nil
}

func stripManagedGroups(groups []any) ([]any, bool) {
	out := make([]any, 0, len(groups))
	changed := false
	for _, item := range groups {
		groupMap, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		innerRaw, hasHooks := groupMap["hooks"]
		if !hasHooks {
			if isOrchestrARHookMap(groupMap) {
				changed = true
				continue
			}
			out = append(out, item)
			continue
		}
		innerList, ok := innerRaw.([]any)
		if !ok {
			out = append(out, item)
			continue
		}
		kept := make([]any, 0, len(innerList))
		groupChanged := false
		for _, h := range innerList {
			if hm, ok := h.(map[string]any); ok && isOrchestrARHookMap(hm) {
				groupChanged = true
				changed = true
				continue
			}
			kept = append(kept, h)
		}
		if len(kept) == 0 {
			if groupChanged {
				continue
			}
			out = append(out, item)
			continue
		}
		if groupChanged {
			groupMap["hooks"] = kept
		}
		out = append(out, groupMap)
	}
	return out, changed
}

func isOrchestrARHookMap(m map[string]any) bool {
	cmd, ok := m["command"].(string)
	return ok && isOrchestrARHookCommand(cmd)
}

func isOrchestrARHookCommand(cmd string) bool {
	lower := strings.ToLower(cmd)
	for _, needle := range []string{
		"orchestrar hook ",
		"orchestrar.exe hook ",
		`orchestrar" hook `,
		`orchestrar.exe" hook `,
		`orchestrar' hook `,
		`orchestrar.exe' hook `,
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}
