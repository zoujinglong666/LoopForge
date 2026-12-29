package domain

import (
	"net/url"
	"regexp"
	"strings"
)

var githubRepositoryPath = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var gitlabRepositoryPath = regexp.MustCompile(`^[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+$`)

func looksLikeGitLabHost(host string) bool {
	h := strings.ToLower(host)
	if h == "gitlab.com" || h == "gitlab" {
		return true
	}
	if strings.HasPrefix(h, "gitlab.") || strings.Contains(h, ".gitlab.") {
		return true
	}
	return false
}

// ParseGitLabRepositoryURL recognizes GitLab.com, self-hosted GitLab, and
// pasted GitLab web/MR/tree URLs. Groups may be nested; the web subpage
// marker "/-/..." is stripped before deriving the clone URL.
func ParseGitLabRepositoryURL(raw string) (GongfengRepoInfo, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "git clone ")
	s = strings.Trim(s, "\"'")
	if s == "" || strings.ContainsAny(s, " \t\r\n\\") {
		return GongfengRepoInfo{}, false
	}
	if strings.HasPrefix(s, "gitlab:") {
		rest := strings.TrimPrefix(s, "gitlab:")
		rest = strings.TrimPrefix(rest, "//")
		if rest == "" {
			return GongfengRepoInfo{}, false
		}
		first, _, hasSlash := strings.Cut(rest, "/")
		if hasSlash && strings.Contains(first, ".") {
			s = "https://" + rest
		} else {
			s = "https://gitlab.com/" + rest
		}
	}
	if !strings.Contains(s, "://") {
		if strings.HasPrefix(strings.ToLower(s), "gitlab.com/") || strings.HasPrefix(strings.ToLower(s), "gitlab./") {
			s = "https://" + s
		} else {
			return GongfengRepoInfo{}, false
		}
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Host == "" {
		return GongfengRepoInfo{}, false
	}
	host := strings.ToLower(u.Host)
	pathPart := strings.Trim(u.Path, "/")
	hasMarker := false
	for _, marker := range []string{"/-/", "/merge_requests/", "/issues/", "/tree/", "/blob/", "/commits/"} {
		if i := strings.Index(pathPart, marker); i >= 0 {
			pathPart = pathPart[:i]
			hasMarker = true
			break
		}
	}
	if !looksLikeGitLabHost(host) && !hasMarker {
		return GongfengRepoInfo{}, false
	}
	pathPart = strings.TrimSuffix(pathPart, ".git")
	pathPart = strings.Trim(pathPart, "/")
	if pathPart == "" || !gitlabRepositoryPath.MatchString(pathPart) {
		return GongfengRepoInfo{}, false
	}
	segments := strings.Split(pathPart, "/")
	for _, segment := range segments {
		if segment == "." || segment == ".." || segment == "" {
			return GongfengRepoInfo{}, false
		}
	}
	name := strings.TrimSuffix(segments[len(segments)-1], ".git")
	if name == "" {
		return GongfengRepoInfo{}, false
	}
	base := "https://" + host + "/" + pathPart
	return GongfengRepoInfo{
		Project:  "gitlab:" + host + "/" + pathPart,
		Name:     name,
		WebURL:   base,
		CloneURL: base + ".git",
	}, true
}

// ParseRepositoryURL adds public hosting without changing the upstream adapter.
// The prefixed remote identity prevents collisions with enterprise project IDs.
func ParseRepositoryURL(raw string) (GongfengRepoInfo, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "git clone ")
	s = strings.Trim(s, "\"'")
	if strings.HasPrefix(s, "github:") {
		s = "https://github.com/" + strings.TrimPrefix(s, "github:")
	}
	for _, prefix := range []string{"git@github.com:", "ssh://git@github.com/", "ssh://git@github.com:22/"} {
		if strings.HasPrefix(s, prefix) {
			s = "https://github.com/" + strings.TrimPrefix(s, prefix)
			break
		}
	}
	if strings.HasPrefix(s, "github.com/") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err == nil && u.Host == "github.com" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) < 2 {
			return GongfengRepoInfo{}, false
		}
		path := parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
		if !githubRepositoryPath.MatchString(path) || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
			return GongfengRepoInfo{}, false
		}
		base := "https://github.com/" + path
		return GongfengRepoInfo{Project: "github:" + path, Name: strings.TrimSuffix(parts[1], ".git"), WebURL: base, CloneURL: base + ".git"}, true
	}
	if !strings.ContainsAny(s, ":@") {
		host, _, _ := strings.Cut(s, "/")
		if !IsGongfengHost(host) {
			return GongfengRepoInfo{}, false
		}
	}
	return ParseGongfengRepoURL(raw)
}
