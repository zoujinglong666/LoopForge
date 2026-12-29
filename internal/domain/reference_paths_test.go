package domain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReferencePathsNormalizeValidateAndMounts(t *testing.T) {
	if got := NormalizeReferencePaths([]string{`D:\workCode\backend`}); len(got) != 1 || got[0] != "/mnt/d/workCode/backend" {
		t.Fatalf("windows path normalized = %v", got)
	}
	if _, err := ValidateReferencePaths([]string{"relative/backend"}); err == nil || !strings.Contains(err.Error(), "绝对路径") {
		t.Fatalf("relative path err = %v", err)
	}
	if _, err := ValidateReferencePaths([]string{"/etc"}); err == nil {
		t.Fatal("sensitive host path accepted")
	}
	root := t.TempDir()
	backend := filepath.Join(root, "backend")
	if err := os.MkdirAll(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateReferencePaths([]string{file}); err == nil || !strings.Contains(err.Error(), "目录") {
		t.Fatalf("file path err = %v", err)
	}
	got, err := ValidateReferencePaths([]string{backend, backend})
	if err != nil || len(got) != 1 || got[0] != backend {
		t.Fatalf("validated reference paths = %v err=%v", got, err)
	}
	mounts := ReferenceMounts([]string{backend})
	if len(mounts) != 1 || mounts[0].Name != "backend" || mounts[0].HostPath != backend {
		t.Fatalf("mounts = %+v", mounts)
	}
}

func TestReferenceMountsDeduplicateGeneratedNames(t *testing.T) {
	mounts := ReferenceMounts([]string{"/a/foo", "/b/foo", "/c/foo-2", "/d/a b", "/e/a-b"})
	if len(mounts) != 5 {
		t.Fatalf("mounts = %+v", mounts)
	}
	seen := map[string]bool{}
	for _, mount := range mounts {
		if mount.Name == "" || seen[mount.Name] {
			t.Fatalf("duplicate or empty mount name in %+v", mounts)
		}
		seen[mount.Name] = true
	}
}
