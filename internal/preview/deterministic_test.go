package preview

import (
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func writeDeterministicFixture(t *testing.T, root, rel, body string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPlanDeterministicBuildViteProject(t *testing.T) {
	workspace := t.TempDir()
	writeDeterministicFixture(t, workspace, "web/package.json", `{"scripts":{"build":"vite build"},"devDependencies":{"vite":"5.0.0"}}`)
	writeDeterministicFixture(t, workspace, "web/package-lock.json", `{}`)

	plan, err := DeterministicPlanForRun(workspace,
		domain.Run{Repositories: []domain.RepositoryContext{{Name: "web", WorkspaceDir: "web"}}},
		&domain.PreviewContract{Enabled: true, SourcePath: "dist", IndexFile: "index.html"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Targets) != 1 {
		t.Fatalf("targets = %+v", plan.Targets)
	}
	target := plan.Targets[0]
	if target.RepoDir != "web" || target.OutputDir != "dist" || target.EntryFile != "index.html" || target.PackageManager != "npm" || target.Static {
		t.Fatalf("target = %+v", target)
	}
	for _, want := range []string{
		"npm ci --prefer-offline",
		"npm run build -- --base=./",
		"cp -a \"$SRC\"/. \"$TARGET\"/",
		"$TARGET/index.html",
	} {
		if !strings.Contains(plan.Script, want) {
			t.Errorf("script missing %q:\n%s", want, plan.Script)
		}
	}
}

func TestPlanDeterministicBuildVariantScriptAndViteBinary(t *testing.T) {
	workspace := t.TempDir()
	writeDeterministicFixture(t, workspace, "web/index.html", "<html>source</html>")
	writeDeterministicFixture(t, workspace, "web/package.json", `{"scripts":{"build:static":"node --max_old_space_size=8000 ./node_modules/vite/bin/vite.js build --mode static"},"devDependencies":{"vite":"5.0.0"}}`)
	writeDeterministicFixture(t, workspace, "web/package-lock.json", `{}`)
	plan, err := DeterministicPlanForRun(workspace,
		domain.Run{Repositories: []domain.RepositoryContext{{Name: "web", WorkspaceDir: "web"}}},
		&domain.PreviewContract{Enabled: true, SourcePath: "dist", IndexFile: "index.html"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := plan.Targets[0]
	if target.Static || target.ScriptName != "build:static" {
		t.Fatalf("target = %+v", target)
	}
	if !strings.Contains(plan.Script, "npm run build:static -- --base=./") {
		t.Fatalf("script did not pick build:static with relative base:\n%s", plan.Script)
	}
	// A stale yarn.lock must not break builds when yarn is not installed; the
	// script selects the available manager at runtime.
	writeDeterministicFixture(t, workspace, "web/yarn.lock", "")
	plan, err = DeterministicPlanForRun(workspace,
		domain.Run{Repositories: []domain.RepositoryContext{{Name: "web", WorkspaceDir: "web"}}},
		&domain.PreviewContract{Enabled: true, SourcePath: "dist", IndexFile: "index.html"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Targets[0].PackageManager != "yarn" || !strings.Contains(plan.Script, "command -v yarn") || !strings.Contains(plan.Script, "npm run build:static -- --base=./") {
		t.Fatalf("script did not add npm build fallback:\n%s", plan.Script)
	}
}

func TestDeterministicRecipeCachePersistsAcrossRuns(t *testing.T) {
	workspace := t.TempDir()
	recipeDir := t.TempDir()
	writeDeterministicFixture(t, workspace, "web/index.html", "<html>source</html>")
	writeDeterministicFixture(t, workspace, "web/package.json", `{"scripts":{"build":"vite build"},"devDependencies":{"vite":"5.0.0"}}`)
	writeDeterministicFixture(t, workspace, "web/package-lock.json", `{}`)
	run := domain.Run{Repositories: []domain.RepositoryContext{{RepositoryID: "repo-web", Name: "web", WorkspaceDir: "web"}}}
	contract := &domain.PreviewContract{Enabled: true, SourcePath: "dist", IndexFile: "index.html"}
	first, err := DeterministicPlanForRunWithRecipeCache(workspace, run, contract, nil, recipeDir)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(recipeDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("recipe cache entries = %d, err=%v", len(entries), err)
	}
	second, err := DeterministicPlanForRunWithRecipeCache(workspace, run, contract, nil, recipeDir)
	if err != nil {
		t.Fatal(err)
	}
	if second.Targets[0].ScriptName != "build" || second.Targets[0].PackageManager != first.Targets[0].PackageManager {
		t.Fatalf("cached recipe changed target: %+v", second.Targets[0])
	}
}

func TestDeterministicBuildReusesCrossRunCache(t *testing.T) {
	for _, bin := range []string{"sh", "node", "npm", "git", "sha256sum"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " is unavailable")
		}
	}
	workspace := t.TempDir()
	cacheDir := t.TempDir()
	writeDeterministicFixture(t, workspace, "web/index.html", "<html>source</html>")
	writeDeterministicFixture(t, workspace, "web/package.json", `{"scripts":{"build":"node build.js"}}`)
	writeDeterministicFixture(t, workspace, "web/build.js", `
const fs = require('fs');
fs.mkdirSync('dist/assets', {recursive:true});
fs.writeFileSync('dist/index.html', '<html><script src="./assets/app.js"></script></html>');
fs.writeFileSync('dist/assets/app.js', 'console.log("cached")');
`)
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Join(workspace, "web")
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "init")
	plan, err := DeterministicPlanForRun(workspace,
		domain.Run{Repositories: []domain.RepositoryContext{{RepositoryID: "repo-web", Name: "web", WorkspaceDir: "web"}}},
		&domain.PreviewContract{Enabled: true, SourcePath: "dist", IndexFile: "index.html"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	runScript := func() string {
		cmd := exec.Command("sh", "-c", plan.Script)
		cmd.Dir = workspace
		cmd.Env = append(os.Environ(), "LOOPFORGE_BUILD_CACHE="+cacheDir, "npm_config_offline=true", "npm_config_audit=false", "npm_config_fund=false")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("script failed: %v\n%s", err, out)
		}
		return string(out)
	}
	if out := runScript(); !strings.Contains(out, "执行构建") {
		t.Fatalf("first run did not build:\n%s", out)
	}
	if out := runScript(); !strings.Contains(out, "复用构建缓存") {
		t.Fatalf("second run did not reuse the build cache:\n%s", out)
	}
	entry, err := os.ReadFile(filepath.Join(workspace, "dist", "index.html"))
	if err != nil || !strings.Contains(string(entry), "./assets/app.js") {
		t.Fatalf("cached output = %q err=%v", entry, err)
	}
}

func TestPlanDeterministicBuildStaticAndUnsupported(t *testing.T) {
	workspace := t.TempDir()
	writeDeterministicFixture(t, workspace, "site/index.html", "<html>ok</html>")
	plan, err := DeterministicPlanForRun(workspace,
		domain.Run{Repositories: []domain.RepositoryContext{{Name: "site", WorkspaceDir: "site"}}},
		&domain.PreviewContract{Enabled: true}, nil)
	if err != nil || len(plan.Targets) != 1 || !plan.Targets[0].Static {
		t.Fatalf("static plan = %+v err=%v", plan, err)
	}

	writeDeterministicFixture(t, workspace, "broken/package.json", `{"scripts":{"dev":"vite"}}`)
	writeDeterministicFixture(t, workspace, "broken/vite.config.ts", "export default {}")
	if _, err := DeterministicPlanForRun(workspace,
		domain.Run{Repositories: []domain.RepositoryContext{{Name: "broken", WorkspaceDir: "broken"}}},
		&domain.PreviewContract{Enabled: true}, nil); !errors.Is(err, ErrDeterministicUnsupported) {
		t.Fatalf("unsupported project err = %v", err)
	}
}

func TestDeterministicReposForMultipleRepositories(t *testing.T) {
	run := domain.Run{
		ID: "multi-plan",
		WorkflowSnapshot: domain.WorkflowDefinition{Preview: &domain.PreviewContract{
			Enabled: true, SourcePath: "dist-output", IndexFile: "index.html",
		}},
		Repositories: []domain.RepositoryContext{
			{Name: "api", WorkspaceDir: "api"},
			{Name: "shop", WorkspaceDir: "shop"},
		},
	}
	multi := run.RepositoryPreviewBuild(2)
	repos := DeterministicRepos(run, run.WorkflowSnapshot.Preview, multi)
	if len(repos) != 2 {
		t.Fatalf("repos = %+v", repos)
	}
	if repos[1].OutputDir != path.Join(multi.SourcePath, domain.RepositoryPreviewSiteDir(1)) || repos[1].EntryFile != "index.html" {
		t.Fatalf("multi output = %+v", repos[1])
	}
}

func TestDeterministicBuildScriptStagesOutput(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is unavailable")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is unavailable")
	}
	workspace := t.TempDir()
	writeDeterministicFixture(t, workspace, "web/index.html", "<html>source</html>")
	writeDeterministicFixture(t, workspace, "web/package.json", `{"scripts":{"build":"node build.js"}}`)
	writeDeterministicFixture(t, workspace, "web/build.js", `
const fs = require('fs');
fs.mkdirSync('dist/assets', {recursive:true});
fs.writeFileSync('dist/index.html', '<html><script src="./assets/app.js"></script></html>');
fs.writeFileSync('dist/assets/app.js', 'console.log("ok")');
`)
	plan, err := DeterministicPlanForRun(workspace,
		domain.Run{Repositories: []domain.RepositoryContext{{Name: "web", WorkspaceDir: "web"}}},
		&domain.PreviewContract{Enabled: true, SourcePath: "dist", IndexFile: "index.html"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", plan.Script)
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(), "npm_config_offline=true", "npm_config_audit=false", "npm_config_fund=false")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	entry, err := os.ReadFile(filepath.Join(workspace, "dist", "index.html"))
	if err != nil || !strings.Contains(string(entry), "./assets/app.js") {
		t.Fatalf("staged entry = %q err=%v", entry, err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "dist", "assets", "app.js")); err != nil {
		t.Fatalf("staged asset missing: %v", err)
	}
}
