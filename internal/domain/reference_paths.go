package domain

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ReferenceMount is a local absolute directory exposed read-only inside a run
// sandbox at .agentflow/reference/<Name>. The original directory is never
// writable by the agent.
type ReferenceMount struct {
	Name     string `json:"name"`
	HostPath string `json:"hostPath"`
}

func normalizeReferencePath(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if value[0] == '"' && value[len(value)-1] == '"' && len(value) >= 2 {
		value = strings.TrimSpace(value[1 : len(value)-1])
	}
	// Accept Windows drive paths typed from the browser, e.g. D:\work\backend.
	if len(value) >= 2 && value[1] == ':' && unicode.IsLetter(rune(value[0])) {
		drive := strings.ToLower(string(value[0]))
		rest := strings.ReplaceAll(value[2:], "\\", "/")
		if rest != "" && !strings.HasPrefix(rest, "/") {
			rest = "/" + rest
		}
		value = "/mnt/" + drive + rest
	} else {
		value = strings.ReplaceAll(value, "\\", "/")
	}
	if !strings.HasPrefix(value, "/") {
		return "", fmt.Errorf("只读参考代码路径必须是本机绝对路径：%s", raw)
	}
	clean := filepath.Clean(value)
	if clean == "/" {
		return "", fmt.Errorf("不能把整个根目录设为只读参考代码")
	}
	return clean, nil
}

// NormalizeReferencePaths cleans and deduplicates configured read-only local
// code paths. Invalid relative entries are ignored on read paths; write
// handlers use ValidateReferencePaths for actionable errors.
func NormalizeReferencePaths(entries []string) []string {
	out := make([]string, 0, len(entries))
	seen := map[string]bool{}
	for _, entry := range entries {
		for _, line := range strings.FieldsFunc(entry, func(r rune) bool {
			return r == '\n' || r == '\r'
		}) {
			path, err := normalizeReferencePath(line)
			if err != nil || path == "" || seen[path] {
				continue
			}
			seen[path] = true
			out = append(out, path)
		}
	}
	return out
}

func blockedReferencePath(path string) bool {
	for _, prefix := range []string{"/proc", "/sys", "/dev", "/etc", "/root", "/opt/loopforge", "/run"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// ValidateReferencePaths resolves absolute local directories for read-only
// mounting. Relative paths, missing paths and platform/sensitive host paths
// are rejected. Symlinks are resolved before checking the blocked prefixes.
func ValidateReferencePaths(entries []string) ([]string, error) {
	normalized := NormalizeReferencePaths(entries)
	// Report non-empty raw entries that were rejected as relative paths.
	for _, entry := range entries {
		for _, line := range strings.FieldsFunc(entry, func(r rune) bool { return r == '\n' || r == '\r' }) {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if _, err := normalizeReferencePath(line); err != nil {
				return nil, err
			}
		}
	}
	out := make([]string, 0, len(normalized))
	seen := map[string]bool{}
	for _, path := range normalized {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("只读参考代码路径不存在或无法访问：%s", path)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("只读参考代码路径必须是目录：%s", path)
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, fmt.Errorf("无法解析只读参考代码路径：%s", path)
		}
		if blockedReferencePath(resolved) {
			return nil, fmt.Errorf("该路径不允许作为只读参考代码：%s", path)
		}
		if seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	return out, nil
}

// ReferenceMounts derives stable, safe workspace directory names for each
// read-only reference root. Duplicate basenames get a numeric suffix.
func ReferenceMounts(paths []string) []ReferenceMount {
	mounts := make([]ReferenceMount, 0, len(paths))
	used := map[string]bool{}
	for _, path := range NormalizeReferencePaths(paths) {
		base := filepath.Base(path)
		var b strings.Builder
		for _, r := range base {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
				b.WriteRune(r)
			} else {
				b.WriteRune('-')
			}
		}
		baseName := strings.Trim(b.String(), ".-")
		if baseName == "" {
			baseName = "reference"
		}
		name := baseName
		for suffix := 2; used[name]; suffix++ {
			name = fmt.Sprintf("%s-%d", baseName, suffix)
		}
		used[name] = true
		mounts = append(mounts, ReferenceMount{Name: name, HostPath: path})
	}
	return mounts
}
