package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestProcessSandboxBwrapDependencyCacheMountAndEnvironment(t *testing.T) {
	workspace := t.TempDir()
	cache := filepath.Join(t.TempDir(), "cache")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	sandbox := &processSandbox{
		id:        "cache",
		workspace: workspace,
		driver:    "bwrap",
		profile:   domain.SandboxProfile{Driver: domain.SandboxDriverBwrap},
		requirements: SandboxRequirements{
			dependencyCachePath: cache,
		},
	}
	args, err := bwrapArgsCommand(workspace, sandbox.requirements)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--bind "+cache+" "+bwrapDependencyCacheMount) {
		t.Fatalf("bwrap args missing dependency cache mount: %s", joined)
	}
	env := sandbox.dependencyCacheEnvironment()
	if env["NPM_CONFIG_CACHE"] != bwrapDependencyCacheMount+"/npm" ||
		env["npm_config_store_dir"] != bwrapDependencyCacheMount+"/pnpm" ||
		env["YARN_GLOBAL_FOLDER"] != bwrapDependencyCacheMount+"/yarn" ||
		env["LOOPFORGE_BUILD_CACHE"] != bwrapDependencyCacheMount+"/build-cache" {
		t.Fatalf("bwrap cache env = %+v", env)
	}
	sandbox.requirements.dependencyCachePath = ""
	if got := sandbox.dependencyCacheEnvironment(); len(got) != 0 {
		t.Fatalf("cache env without mount = %+v", got)
	}
}

func TestBwrapDependencyCacheSharedRootIsPrepared(t *testing.T) {
	manager := NewManager(t.TempDir())
	profile := domain.SandboxProfile{ID: "native", Driver: domain.SandboxDriverBwrap}
	root := manager.sharedDependencyCacheRoot()
	first, err := prepareDependencyCache(root, "bwrap", profile)
	if err != nil {
		t.Fatal(err)
	}
	second, err := prepareDependencyCache(root, "bwrap", profile)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || !filepath.IsAbs(first) {
		t.Fatalf("shared cache paths differ: %q %q", first, second)
	}
	if info, err := os.Stat(first); err != nil || !info.IsDir() {
		t.Fatalf("shared cache dir = %v %v", info, err)
	}
}
