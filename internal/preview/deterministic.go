package preview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"agentflow/internal/domain"
)

// ErrDeterministicUnsupported means the project shape is not handled by the
// deterministic builder and the preview node should fall back to the model.
var ErrDeterministicUnsupported = errors.New("deterministic preview build is not supported for this project")

// DeterministicRepo describes one repository checkout and where its built
// static site must be staged inside the run workspace.
type DeterministicRepo struct {
	Name      string
	RepoKey   string // stable repository identity used by the build recipe cache
	Dir       string // workspace-relative checkout directory; "." is the root
	OutputDir string // workspace-relative static output directory
	EntryFile string // entry file relative to OutputDir, usually index.html
}

type DeterministicTarget struct {
	Name           string
	RepoDir        string
	OutputDir      string
	EntryFile      string
	Static         bool
	PackageManager string
	ScriptName     string
	BuildScript    string
}

type DeterministicBuild struct {
	Targets []DeterministicTarget
	Script  string
}

type previewPackageJSON struct {
	PackageManager  string            `json:"packageManager"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

// PlanDeterministicBuild inspects repositories in workspace and produces a
// shell script that installs dependencies (using the package manager download
// cache when available), builds each frontend, and stages its static output.
func PlanDeterministicBuild(workspace string, repos []DeterministicRepo) (*DeterministicBuild, error) {
	return planDeterministicBuild(workspace, repos, "")
}

// planDeterministicBuild optionally persists the detected build recipe per
// repository. The recipe is reused only while package.json and lockfiles keep
// the same fingerprint.
func planDeterministicBuild(workspace string, repos []DeterministicRepo, recipeCacheDir string) (*DeterministicBuild, error) {
	if strings.TrimSpace(workspace) == "" || len(repos) == 0 {
		return nil, ErrDeterministicUnsupported
	}
	workspace, err := filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	var targets []DeterministicTarget
	for _, repo := range repos {
		dir := strings.TrimSpace(repo.Dir)
		if dir == "" {
			dir = "."
		}
		dir = path.Clean(strings.ReplaceAll(dir, "\\", "/"))
		if dir == ".." || strings.HasPrefix(dir, "../") || strings.HasPrefix(dir, "/") {
			return nil, fmt.Errorf("invalid preview repository dir %q", repo.Dir)
		}
		output := path.Clean(strings.ReplaceAll(strings.TrimSpace(repo.OutputDir), "\\", "/"))
		if output == "." || output == "" || output == ".." || strings.HasPrefix(output, "../") || strings.HasPrefix(output, "/") {
			return nil, fmt.Errorf("invalid preview output dir %q", repo.OutputDir)
		}
		entry := path.Clean(strings.ReplaceAll(strings.TrimSpace(repo.EntryFile), "\\", "/"))
		if entry == "" || entry == "." || entry == ".." || strings.HasPrefix(entry, "../") || strings.HasPrefix(entry, "/") {
			entry = "index.html"
		}
		absRepo := workspace
		if dir != "." {
			absRepo = filepath.Join(workspace, filepath.FromSlash(dir))
		}
		found, _ := domain.DetectFrontendProject(absRepo)
		if !found {
			continue
		}
		target, err := inspectDeterministicTarget(absRepo, repo.Name, repo.RepoKey, dir, output, entry, recipeCacheDir)
		if err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		return nil, ErrDeterministicUnsupported
	}
	build := &DeterministicBuild{Targets: targets}
	build.Script = deterministicBuildScript(targets)
	return build, nil
}

type previewBuildRecipe struct {
	Fingerprint    string `json:"fingerprint"`
	Static         bool   `json:"static,omitempty"`
	PackageManager string `json:"packageManager,omitempty"`
	ScriptName     string `json:"scriptName,omitempty"`
	BuildScript    string `json:"buildScript,omitempty"`
}

func previewRecipeFingerprint(absRepo string) string {
	hash := sha256.New()
	for _, name := range []string{"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lockb", "bun.lock"} {
		_, _ = hash.Write([]byte(name))
		_, _ = hash.Write([]byte{0})
		raw, err := os.ReadFile(filepath.Join(absRepo, name))
		if err != nil {
			_, _ = hash.Write([]byte("missing"))
		} else {
			_, _ = hash.Write(raw)
		}
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func recipeCacheFile(recipeCacheDir, repoKey string) string {
	if strings.TrimSpace(recipeCacheDir) == "" || strings.TrimSpace(repoKey) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(repoKey)))
	return filepath.Join(recipeCacheDir, fmt.Sprintf("%x.json", sum[:16]))
}

func loadCachedRecipe(path, fingerprint string) (previewBuildRecipe, bool) {
	if path == "" {
		return previewBuildRecipe{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return previewBuildRecipe{}, false
	}
	var recipe previewBuildRecipe
	if json.Unmarshal(raw, &recipe) != nil || recipe.Fingerprint != fingerprint {
		return previewBuildRecipe{}, false
	}
	return recipe, true
}

func saveCachedRecipe(path string, recipe previewBuildRecipe) {
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	raw, err := json.Marshal(recipe)
	if err != nil {
		return
	}
	temp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if err := os.WriteFile(temp, raw, 0o644); err != nil {
		return
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
	}
}

func inspectDeterministicTarget(absRepo, name, repoKey, dir, output, entry, recipeCacheDir string) (DeterministicTarget, error) {
	target := DeterministicTarget{
		Name:      strings.TrimSpace(name),
		RepoDir:   dir,
		OutputDir: output,
		EntryFile: entry,
	}
	if target.Name == "" {
		target.Name = dir
	}
	pkgPath := filepath.Join(absRepo, "package.json")
	raw, err := os.ReadFile(pkgPath)
	recipePath := recipeCacheFile(recipeCacheDir, repoKey)
	fingerprint := previewRecipeFingerprint(absRepo)
	if os.IsNotExist(err) {
		// A plain static directory: copy it without an install/build step.
		if info, statErr := os.Stat(filepath.Join(absRepo, filepath.FromSlash(entry))); statErr == nil && info.Mode().IsRegular() {
			target.Static = true
			saveCachedRecipe(recipePath, previewBuildRecipe{Fingerprint: fingerprint, Static: true})
			return target, nil
		}
		return DeterministicTarget{}, fmt.Errorf("%w: %s has no package.json or %s", ErrDeterministicUnsupported, dir, entry)
	}
	if err != nil {
		return DeterministicTarget{}, err
	}
	var pkg previewPackageJSON
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return DeterministicTarget{}, fmt.Errorf("%w: invalid %s/package.json: %v", ErrDeterministicUnsupported, dir, err)
	}
	if cached, ok := loadCachedRecipe(recipePath, fingerprint); ok {
		if cached.Static {
			target.Static = true
			return target, nil
		}
		if cached.ScriptName != "" && cached.BuildScript != "" && cached.PackageManager != "" &&
			strings.TrimSpace(pkg.Scripts[cached.ScriptName]) == cached.BuildScript {
			target.ScriptName = cached.ScriptName
			target.BuildScript = cached.BuildScript
			target.PackageManager = cached.PackageManager
			return target, nil
		}
	}
	scriptName, buildScript := chooseBuildScript(pkg.Scripts)
	if scriptName == "" || buildScript == "" {
		if info, statErr := os.Stat(filepath.Join(absRepo, filepath.FromSlash(entry))); statErr == nil && info.Mode().IsRegular() {
			// A repository without a real build script but with a root index
			// is only a plain static site when it has no frontend dependencies.
			if len(pkg.Dependencies) == 0 && len(pkg.DevDependencies) == 0 {
				target.Static = true
				saveCachedRecipe(recipePath, previewBuildRecipe{Fingerprint: fingerprint, Static: true})
				return target, nil
			}
		}
		return DeterministicTarget{}, fmt.Errorf("%w: %s/package.json has no frontend build script", ErrDeterministicUnsupported, dir)
	}
	pm := detectPackageManager(absRepo, pkg)
	target.ScriptName = scriptName
	target.BuildScript = buildScript
	target.PackageManager = pm
	saveCachedRecipe(recipePath, previewBuildRecipe{
		Fingerprint: fingerprint, PackageManager: pm, ScriptName: scriptName, BuildScript: buildScript,
	})
	return target, nil
}

// chooseBuildScript prefers the conventional build script, then common
// environment variants such as build:static / build:pro used by enterprise
// Vue/React templates (which often have no plain "build" script).
func chooseBuildScript(scripts map[string]string) (string, string) {
	if len(scripts) == 0 {
		return "", ""
	}
	preferred := []string{
		"build", "build:static", "build:prod", "build:production", "build:pro",
		"build:client", "build:web", "build:app", "build:release", "build:uat", "build:test", "build:dev",
	}
	for _, name := range preferred {
		if !safeScriptName(name) {
			continue
		}
		if cmd := strings.TrimSpace(scripts[name]); cmd != "" {
			return name, cmd
		}
	}
	names := make([]string, 0, len(scripts))
	for name := range scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !strings.HasPrefix(strings.ToLower(name), "build") || !safeScriptName(name) {
			continue
		}
		cmd := strings.TrimSpace(scripts[name])
		if cmd != "" && looksLikeFrontendBuild(cmd) {
			return name, cmd
		}
	}
	return "", ""
}

func safeScriptName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ':' || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func looksLikeFrontendBuild(command string) bool {
	lower := strings.ToLower(command)
	for _, token := range []string{"vite", "webpack", "rspack", "vue-cli-service", "react-scripts", "next build", "nuxt build", "ng build", "astro build", "svelte-kit"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func detectPackageManager(absRepo string, pkg previewPackageJSON) string {
	if declared := strings.TrimSpace(pkg.PackageManager); declared != "" {
		if name, _, ok := strings.Cut(declared, "@"); ok && name != "" {
			switch name {
			case "pnpm", "yarn", "bun", "npm":
				if fileExists(filepath.Join(absRepo, packageManagerLockfile(name))) || name == "npm" {
					return name
				}
			}
		}
	}
	for _, candidate := range []struct {
		name string
		file string
	}{
		{"pnpm", "pnpm-lock.yaml"},
		{"yarn", "yarn.lock"},
		{"bun", "bun.lockb"},
		{"bun", "bun.lock"},
		{"npm", "package-lock.json"},
		{"npm", "npm-shrinkwrap.json"},
	} {
		if fileExists(filepath.Join(absRepo, candidate.file)) {
			return candidate.name
		}
	}
	return "npm"
}

func packageManagerLockfile(name string) string {
	switch name {
	case "pnpm":
		return "pnpm-lock.yaml"
	case "yarn":
		return "yarn.lock"
	case "bun":
		return "bun.lockb"
	default:
		return "package-lock.json"
	}
}

func fileExists(file string) bool {
	info, err := os.Stat(file)
	return err == nil && !info.IsDir()
}

func deterministicBuildScript(targets []DeterministicTarget) string {
	var b strings.Builder
	b.WriteString("set -e\n")
	b.WriteString("ROOT=\"$(pwd -P)\"\n")
	b.WriteString("MARKER=\"$ROOT/.agentflow/.preview-build-marker\"\n")
	b.WriteString("stage() { printf '%s\\n' \"[preview] $1\"; }\n")
	b.WriteString("REAL_NODE=\"$(command -v node || true)\"\n")
	b.WriteString("if [ -n \"$REAL_NODE\" ]; then\n")
	b.WriteString("  WRAP=\"$ROOT/.agentflow/preview-bin\"\n")
	b.WriteString("  mkdir -p \"$WRAP\"\n")
	b.WriteString("  cat > \"$WRAP/node\" <<'LOOPFORGE_NODE_WRAPPER'\n")
	b.WriteString("#!/bin/sh\n")
	b.WriteString("REAL_NODE=\"$LOOPFORGE_REAL_NODE\"\n")
	b.WriteString("HEAP=\"${LOOPFORGE_NODE_HEAP_MB:-}\"\n")
	b.WriteString("MAX=\"${LOOPFORGE_NODE_HEAP_MAX_MB:-6144}\"\n")
	b.WriteString("REQUESTED=\"\"\n")
	b.WriteString("count=$#\n")
	b.WriteString("i=0\n")
	b.WriteString("while [ \"$i\" -lt \"$count\" ]; do\n")
	b.WriteString("  a=$1\n")
	b.WriteString("  shift\n")
	b.WriteString("  case \"$a\" in\n")
	b.WriteString("    --max_old_space_size=*) REQUESTED=\"${a#*=}\" ;;\n")
	b.WriteString("    --max-old-space-size=*) REQUESTED=\"${a#*=}\" ;;\n")
	b.WriteString("    *) set -- \"$@\" \"$a\" ;;\n")
	b.WriteString("  esac\n")
	b.WriteString("  i=$((i+1))\n")
	b.WriteString("done\n")
	b.WriteString("if [ -z \"$HEAP\" ]; then\n")
	b.WriteString("  if [ -n \"$REQUESTED\" ] && [ \"$REQUESTED\" -le \"$MAX\" ] 2>/dev/null; then HEAP=\"$REQUESTED\"; else HEAP=\"$MAX\"; fi\n")
	b.WriteString("fi\n")
	b.WriteString("exec \"$REAL_NODE\" --max-old-space-size=\"$HEAP\" \"$@\"\n")
	b.WriteString("LOOPFORGE_NODE_WRAPPER\n")
	b.WriteString("  chmod +x \"$WRAP/node\"\n")
	b.WriteString("  export LOOPFORGE_REAL_NODE=\"$REAL_NODE\"\n")
	b.WriteString("  PATH=\"$WRAP:$PATH\"\n")
	b.WriteString("  export PATH\n")
	b.WriteString("fi\n")
	b.WriteString("find_output_dir() {\n")
	b.WriteString("  local entry=\"$1\"\n")
	b.WriteString("  local found=\n")
	b.WriteString("  found=$(find . -name \"$entry\" -type f -newer \"$MARKER\" \\\n")
	b.WriteString("    -not -path './node_modules/*' -not -path './.git/*' -not -path './src/*' \\\n")
	b.WriteString("    -not -path './public/*' -not -path './.agentflow/*' -not -path './test/*' -not -path './tests/*' \\\n")
	b.WriteString("    -not -path './static/*' -not -path './docs/*' \\\n")
	b.WriteString("    2>/dev/null | sort | head -n 1)\n")
	b.WriteString("  if [ -n \"$found\" ]; then dirname \"$found\"; return 0; fi\n")
	b.WriteString("  for d in dist build out .output/public dist-dev dist-prod; do\n")
	b.WriteString("    if [ -f \"$d/$entry\" ]; then printf '%s\\n' \"$d\"; return 0; fi\n")
	b.WriteString("  done\n")
	b.WriteString("  found=$(find . -name \"$entry\" -type f \\\n")
	b.WriteString("    -not -path './node_modules/*' -not -path './.git/*' -not -path './src/*' \\\n")
	b.WriteString("    -not -path './public/*' -not -path './.agentflow/*' -not -path './test/*' -not -path './tests/*' \\\n")
	b.WriteString("    -not -path './static/*' -not -path './docs/*' -not -path './index.html' \\\n")
	b.WriteString("    2>/dev/null | sort | head -n 1)\n")
	b.WriteString("  [ -n \"$found\" ] || return 1\n")
	b.WriteString("  dirname \"$found\"\n")
	b.WriteString("}\n")
	for _, target := range targets {
		b.WriteString("\nstage " + shellQuote("构建 "+target.Name) + "\n")
		b.WriteString("cd \"$ROOT/" + escapeShellDouble(target.RepoDir) + "\"\n")
		if target.Static {
			b.WriteString("stage " + shellQuote("复制静态站点 "+target.Name) + "\n")
		} else {
			b.WriteString("CACHE_DIR=\"\"\n")
			b.WriteString("if [ -n \"${LOOPFORGE_BUILD_CACHE:-}\" ]; then\n")
			b.WriteString("  HEAD=\"$(git rev-parse HEAD 2>/dev/null || true)\"\n")
			b.WriteString("  if [ -n \"$HEAD\" ]; then\n")
			b.WriteString("    TRACKED=\"$(git diff HEAD --binary 2>/dev/null | sha256sum | cut -d' ' -f1)\"\n")
			b.WriteString("    UNTRACKED=\"$(git ls-files --others --exclude-standard 2>/dev/null | while IFS= read -r f; do case \"$f\" in node_modules/*|dist/*|dist-dev/*|build/*|out/*|.output/*|.agentflow/*) continue;; esac; if [ -f \"$f\" ]; then sha256sum \"$f\"; fi; done | sha256sum | cut -d' ' -f1)\"\n")
			b.WriteString("    PKG=\"$(sha256sum package.json 2>/dev/null | cut -d' ' -f1)\"\n")
			b.WriteString("    LOCKS=\"\"\n")
			b.WriteString("    for lf in package-lock.json npm-shrinkwrap.json yarn.lock pnpm-lock.yaml bun.lockb bun.lock; do\n")
			b.WriteString("      if [ -f \"$lf\" ]; then LOCKS=\"$LOCKS$(sha256sum \"$lf\" | cut -d' ' -f1)\"; fi\n")
			b.WriteString("    done\n")
			b.WriteString("    RECIPE=" + shellQuote(fmt.Sprintf("%s|%s|%s|%s|%s", target.ScriptName, target.PackageManager, target.BuildScript, target.OutputDir, target.EntryFile)) + "\n")
			b.WriteString("    NODE_VER=\"$(node -v 2>/dev/null || true)\"\n")
			b.WriteString("    KEY=\"$(printf '%s|%s|%s|%s|%s|%s|%s' \"$HEAD\" \"$TRACKED\" \"$UNTRACKED\" \"$PKG\" \"$LOCKS\" \"$RECIPE\" \"$NODE_VER\" | sha256sum | cut -d' ' -f1)\"\n")
			b.WriteString("    mkdir -p \"$LOOPFORGE_BUILD_CACHE\" 2>/dev/null || true\n")
			b.WriteString("    if [ -d \"$LOOPFORGE_BUILD_CACHE\" ]; then CACHE_DIR=\"$LOOPFORGE_BUILD_CACHE/preview-$KEY\"; fi\n")
			b.WriteString("  fi\n")
			b.WriteString("fi\n")
			b.WriteString("if [ -n \"$CACHE_DIR\" ] && [ -f \"$CACHE_DIR/.complete\" ] && [ -f \"$CACHE_DIR/output/" + escapeShellDouble(target.EntryFile) + "\" ]; then\n")
			b.WriteString("  stage " + shellQuote("复用构建缓存 "+target.Name) + "\n")
			b.WriteString("  SRC=\"$CACHE_DIR/output\"\n")
			b.WriteString("else\n")
			b.WriteString(deterministicInstallScript(target))
			b.WriteString("  mkdir -p \"$(dirname \"$MARKER\")\"\n")
			b.WriteString("  : > \"$MARKER\"\n")
			b.WriteString("  stage " + shellQuote("执行构建 "+target.Name) + "\n")
			b.WriteString(targetBuildBlock(target) + "\n")
			b.WriteString("  SRC=\"$(find_output_dir " + shellQuote(target.EntryFile) + " || true)\"\n")
			b.WriteString("  if [ -z \"$SRC\" ] || [ ! -f \"$SRC/" + escapeShellDouble(target.EntryFile) + "\" ]; then\n")
			b.WriteString("    echo " + shellQuote("构建完成但未找到入口文件 "+target.EntryFile) + " >&2\n")
			b.WriteString("    exit 1\n")
			b.WriteString("  fi\n")
			b.WriteString("  if [ -n \"$CACHE_DIR\" ]; then\n")
			b.WriteString("    TMP_CACHE=\"$CACHE_DIR.tmp.$$\"\n")
			b.WriteString("    rm -rf \"$TMP_CACHE\"\n")
			b.WriteString("    mkdir -p \"$TMP_CACHE/output\"\n")
			b.WriteString("    cp -a \"$SRC\"/. \"$TMP_CACHE/output\"/\n")
			b.WriteString("    : > \"$TMP_CACHE/.complete\"\n")
			b.WriteString("    rm -rf \"$CACHE_DIR\"\n")
			b.WriteString("    if ! mv \"$TMP_CACHE\" \"$CACHE_DIR\" 2>/dev/null; then rm -rf \"$TMP_CACHE\"; fi\n")
			b.WriteString("  fi\n")
			b.WriteString("fi\n")
		}
		b.WriteString("TARGET=\"$ROOT/" + escapeShellDouble(target.OutputDir) + "\"\n")
		b.WriteString("mkdir -p \"$(dirname \"$TARGET\")\"\n")
		if target.Static {
			b.WriteString("SRC_ABS=\"$PWD\"\n")
			b.WriteString("if [ \"$SRC_ABS\" != \"$TARGET\" ]; then\n")
			b.WriteString("  rm -rf \"$TARGET\"\n")
			b.WriteString("  mkdir -p \"$TARGET\"\n")
			b.WriteString("  find . -mindepth 1 -maxdepth 1 ! -name .git ! -name node_modules ! -name .agentflow -exec cp -a {} \"$TARGET/\" \\;\n")
			b.WriteString("fi\n")
		} else {
			b.WriteString("SRC_ABS=\"$(cd \"$SRC\" && pwd -P)\"\n")
			b.WriteString("TARGET_ABS=\"\"\n")
			b.WriteString("if [ -d \"$TARGET\" ]; then TARGET_ABS=\"$(cd \"$TARGET\" && pwd -P)\"; fi\n")
			b.WriteString("if [ \"$SRC_ABS\" != \"$TARGET_ABS\" ]; then\n")
			b.WriteString("  rm -rf \"$TARGET\"\n")
			b.WriteString("  mkdir -p \"$TARGET\"\n")
			b.WriteString("  cp -a \"$SRC\"/. \"$TARGET\"/\n")
			b.WriteString("fi\n")
		}
		b.WriteString("if [ ! -f \"$TARGET/" + escapeShellDouble(target.EntryFile) + "\" ]; then\n")
		b.WriteString("  echo " + shellQuote("静态站点缺少入口文件 "+target.OutputDir+"/"+target.EntryFile) + " >&2\n")
		b.WriteString("  exit 1\n")
		b.WriteString("fi\n")
		b.WriteString("cd \"$ROOT\"\n")
	}
	b.WriteString("\nstage \"构建完成\"\n")
	return b.String()
}

func deterministicInstallScript(target DeterministicTarget) string {
	var b strings.Builder
	b.WriteString("if [ ! -d node_modules ]; then\n")
	switch target.PackageManager {
	case "pnpm":
		b.WriteString("  if command -v pnpm >/dev/null 2>&1; then\n")
		b.WriteString("    stage " + shellQuote("安装依赖 (pnpm)") + "\n")
		b.WriteString("    pnpm install --prefer-offline --frozen-lockfile || pnpm install --prefer-offline\n")
		b.WriteString("  elif command -v npm >/dev/null 2>&1; then\n")
		b.WriteString("    stage " + shellQuote("安装依赖 (npm 回退)") + "\n")
		b.WriteString("    if [ -f package-lock.json ] || [ -f npm-shrinkwrap.json ]; then\n")
		b.WriteString("      npm ci --prefer-offline --no-audit --no-fund || npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("    else\n")
		b.WriteString("      npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("    fi\n")
		b.WriteString("  else echo 'pnpm/npm not found' >&2; exit 1; fi\n")
	case "yarn":
		b.WriteString("  if command -v yarn >/dev/null 2>&1; then\n")
		b.WriteString("    stage " + shellQuote("安装依赖 (yarn)") + "\n")
		b.WriteString("    yarn install --prefer-offline --non-interactive\n")
		b.WriteString("  elif command -v npm >/dev/null 2>&1; then\n")
		b.WriteString("    stage " + shellQuote("安装依赖 (npm 回退)") + "\n")
		b.WriteString("    if [ -f package-lock.json ] || [ -f npm-shrinkwrap.json ]; then\n")
		b.WriteString("      npm ci --prefer-offline --no-audit --no-fund || npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("    else\n")
		b.WriteString("      npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("    fi\n")
		b.WriteString("  else echo 'yarn/npm not found' >&2; exit 1; fi\n")
	case "bun":
		b.WriteString("  if command -v bun >/dev/null 2>&1; then\n")
		b.WriteString("    stage " + shellQuote("安装依赖 (bun)") + "\n")
		b.WriteString("    bun install --frozen-lockfile || bun install\n")
		b.WriteString("  elif command -v npm >/dev/null 2>&1; then\n")
		b.WriteString("    stage " + shellQuote("安装依赖 (npm 回退)") + "\n")
		b.WriteString("    if [ -f package-lock.json ] || [ -f npm-shrinkwrap.json ]; then\n")
		b.WriteString("      npm ci --prefer-offline --no-audit --no-fund || npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("    else\n")
		b.WriteString("      npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("    fi\n")
		b.WriteString("  else echo 'bun/npm not found' >&2; exit 1; fi\n")
	default:
		b.WriteString("  if ! command -v npm >/dev/null 2>&1; then echo 'npm not found' >&2; exit 1; fi\n")
		b.WriteString("  stage " + shellQuote("安装依赖 (npm)") + "\n")
		b.WriteString("  if [ -f package-lock.json ] || [ -f npm-shrinkwrap.json ]; then\n")
		b.WriteString("    npm ci --prefer-offline --no-audit --no-fund || npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("  else\n")
		b.WriteString("    npm install --prefer-offline --no-audit --no-fund --legacy-peer-deps --package-lock=false\n")
		b.WriteString("  fi\n")
	}
	b.WriteString("fi\n")
	return b.String()
}

func targetBuildBlock(target DeterministicTarget) string {
	preferred := target.PackageManager
	if preferred == "" {
		preferred = "npm"
	}
	npmCommand := targetBuildCommandFor(target, "npm")
	if preferred == "npm" {
		return npmCommand
	}
	pmCommand := targetBuildCommandFor(target, preferred)
	return fmt.Sprintf("if command -v %s >/dev/null 2>&1; then\n  %s\nelif command -v npm >/dev/null 2>&1; then\n  %s\nelse\n  echo %s >&2\n  exit 1\nfi",
		preferred, pmCommand, npmCommand, shellQuote(preferred+"/npm not found"))
}

func targetBuildCommandFor(target DeterministicTarget, manager string) string {
	name := target.ScriptName
	if name == "" {
		name = "build"
	}
	script := target.BuildScript
	viteRelative := containsViteBuild(script) && !strings.Contains(script, "--base")
	switch manager {
	case "pnpm":
		if viteRelative {
			return "pnpm run " + name + " -- --base=./"
		}
		return "pnpm run " + name
	case "yarn":
		if viteRelative {
			return "yarn run " + name + " --base=./"
		}
		return "yarn run " + name
	case "bun":
		if viteRelative {
			return "bun run " + name + " -- --base=./"
		}
		return "bun run " + name
	default:
		if viteRelative {
			return "npm run " + name + " -- --base=./"
		}
		return "npm run " + name
	}
}

func containsViteBuild(script string) bool {
	fields := strings.Fields(strings.ToLower(script))
	for i := 0; i+1 < len(fields); i++ {
		token := strings.Trim(fields[i], "\"'")
		if (token == "vite" || token == "vite.js" || strings.HasSuffix(token, "/vite") || strings.HasSuffix(token, "/vite.js")) && fields[i+1] == "build" {
			return true
		}
	}
	return false
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func escapeShellDouble(value string) string {
	replacer := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$", "`", "\\`")
	return replacer.Replace(value)
}

// DeterministicRepos builds the plan inputs for a single-repository preview or
// a multi-repository repository preview build.
func DeterministicRepos(run domain.Run, contract *domain.PreviewContract, multi *domain.RepositoryPreviewBuild) []DeterministicRepo {
	if multi != nil {
		repos := make([]DeterministicRepo, 0, len(multi.Repositories))
		for i, repo := range multi.Repositories {
			dir := strings.TrimSpace(repo.WorkspaceDir)
			if dir == "" {
				dir = "."
			}
			name := strings.TrimSpace(repo.Name)
			if name == "" {
				name = dir
			}
			repos = append(repos, DeterministicRepo{
				Name:      name,
				RepoKey:   name + "|" + dir,
				Dir:       dir,
				OutputDir: path.Join(multi.SourcePath, domain.RepositoryPreviewSiteDir(i)),
				EntryFile: multi.IndexFile,
			})
		}
		return repos
	}
	if contract == nil {
		contract = &domain.PreviewContract{Enabled: true}
	}
	output := contract.SourceOrDist()
	entry := contract.Index()
	contexts := run.RepositoryContexts()
	if len(contexts) == 0 {
		return []DeterministicRepo{{Name: "workspace", RepoKey: "workspace", Dir: ".", OutputDir: output, EntryFile: entry}}
	}
	repos := make([]DeterministicRepo, 0, len(contexts))
	for _, rc := range contexts {
		dir := strings.TrimSpace(rc.WorkspaceDir)
		if dir == "" {
			dir = "."
		}
		name := strings.TrimSpace(rc.Name)
		if name == "" {
			name = dir
		}
		key := strings.TrimSpace(rc.RepositoryID)
		if key == "" {
			key = strings.TrimSpace(rc.GongfengProjectID)
		}
		if key == "" {
			key = strings.TrimSpace(rc.CloneURL)
		}
		if key == "" {
			key = name + "|" + dir
		}
		repos = append(repos, DeterministicRepo{Name: name, RepoKey: key, Dir: dir, OutputDir: output, EntryFile: entry})
	}
	return repos
}

// DeterministicPlanForRun plans the deterministic build for run using only
// copies of the repository data; target ordering stays stable.
func DeterministicPlanForRun(workspace string, run domain.Run, contract *domain.PreviewContract, multi *domain.RepositoryPreviewBuild) (*DeterministicBuild, error) {
	return DeterministicPlanForRunWithRecipeCache(workspace, run, contract, multi, "")
}

// DeterministicPlanForRunWithRecipeCache also reuses cached build recipes when
// package.json and lockfiles are unchanged.
func DeterministicPlanForRunWithRecipeCache(workspace string, run domain.Run, contract *domain.PreviewContract, multi *domain.RepositoryPreviewBuild, recipeCacheDir string) (*DeterministicBuild, error) {
	repos := DeterministicRepos(run, contract, multi)
	sort.SliceStable(repos, func(i, j int) bool { return repos[i].Dir < repos[j].Dir })
	build, err := planDeterministicBuild(workspace, repos, recipeCacheDir)
	if build != nil {
		sort.SliceStable(build.Targets, func(i, j int) bool { return build.Targets[i].RepoDir < build.Targets[j].RepoDir })
		build.Script = deterministicBuildScript(build.Targets)
	}
	return build, err
}
