package domain

import "testing"

func TestParseGitLabRepositoryURL(t *testing.T) {
	cases := []struct {
		raw     string
		ok      bool
		project string
		clone   string
		name    string
	}{
		{"https://gitlab.com/group/sub/app", true, "gitlab:gitlab.com/group/sub/app", "https://gitlab.com/group/sub/app.git", "app"},
		{"https://gitlab.com/group/sub/app/-/tree/main", true, "gitlab:gitlab.com/group/sub/app", "https://gitlab.com/group/sub/app.git", "app"},
		{"https://gitlab.com/group/sub/app/-/merge_requests/12", true, "gitlab:gitlab.com/group/sub/app", "https://gitlab.com/group/sub/app.git", "app"},
		{"https://gitlab.example.org:8443/team/app.git", true, "gitlab:gitlab.example.org:8443/team/app", "https://gitlab.example.org:8443/team/app.git", "app"},
		{"gitlab:team/app", true, "gitlab:gitlab.com/team/app", "https://gitlab.com/team/app.git", "app"},
		{"gitlab:gitlab.example.org/team/app", true, "gitlab:gitlab.example.org/team/app", "https://gitlab.example.org/team/app.git", "app"},
		{"https://git.example.org/team/app/-/merge_requests/1", true, "gitlab:git.example.org/team/app", "https://git.example.org/team/app.git", "app"},
		{"https://git.example.org/team/app", false, "", "", ""},
		{"https://github.com/acme/app", false, "", "", ""},
		{"https://user:secret@gitlab.com/group/app", false, "", "", ""},
		{"https://gitlab.com/group/../app", false, "", "", ""},
	}
	for _, tc := range cases {
		info, ok := ParseGitLabRepositoryURL(tc.raw)
		if ok != tc.ok {
			t.Fatalf("%s: ok=%v want %v", tc.raw, ok, tc.ok)
		}
		if !ok {
			continue
		}
		if info.Project != tc.project || info.CloneURL != tc.clone || info.Name != tc.name {
			t.Fatalf("%s: got %+v", tc.raw, info)
		}
	}
}
