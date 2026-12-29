package domain

import "strings"

// NormalizeEditScope cleans a user-selected file/directory scope. Entries are
// repository-relative paths or shell-style patterns; absolute paths, home
// paths and parent-directory traversal are rejected.
func NormalizeEditScope(entries []string) []string {
	out := make([]string, 0, len(entries))
	seen := map[string]bool{}
	for _, raw := range entries {
		for _, line := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == '\n' || r == '\r' || r == ','
		}) {
			value := strings.TrimSpace(strings.ReplaceAll(line, "\\", "/"))
			for strings.HasPrefix(value, "./") {
				value = strings.TrimPrefix(value, "./")
			}
			value = strings.TrimRight(value, "/")
			if value == "" || strings.HasPrefix(value, "/") || strings.HasPrefix(value, "~") || strings.ContainsRune(value, '\x00') {
				continue
			}
			bad := false
			for _, segment := range strings.Split(value, "/") {
				if segment == "" || segment == "." || segment == ".." {
					bad = true
					break
				}
			}
			if bad || seen[value] {
				continue
			}
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
