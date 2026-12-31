package repo

import (
	"agentflow/internal/domain"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func codeOnlyTemplate(t *testing.T) GenericTemplate {
	t.Helper()
	raw, err := os.ReadFile("../../migrations/066_code_only_template.sql")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`^INSERT IGNORE INTO generic_templates .*VALUES \('([^']*)','[^']*','(.*)',UTC_TIMESTAMP\(\)\);$`)
	for _, line := range strings.Split(string(raw), "\n") {
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		var template GenericTemplate
		payload := strings.NewReplacer(`\\`, `\`, `''`, `'`).Replace(match[2])
		if err := json.Unmarshal([]byte(payload), &template); err != nil {
			t.Fatal(err)
		}
		if match[1] == CodeOnlyWorkflowID {
			return template
		}
	}
	t.Fatalf("%s missing from migration 066", CodeOnlyWorkflowID)
	return GenericTemplate{}
}

func TestCodeOnlyTemplateEditsAndCommitsOnly(t *testing.T) {
	template := codeOnlyTemplate(t)
	if template.Workflow.ID != CodeOnlyWorkflowID || !template.Workflow.Generic {
		t.Fatalf("workflow identity = %+v", template.Workflow)
	}
	if err := domain.ValidateWorkflowDAG(template.Workflow); err != nil {
		t.Fatal(err)
	}
	if len(template.Workflow.Nodes) != 1 || template.Workflow.Nodes[0].ID != "implement" || template.Workflow.Nodes[0].Type != "agent" {
		t.Fatalf("code-only workflow must have one implement agent node, got %+v", template.Workflow.Nodes)
	}
	if len(template.Workflow.Edges) != 0 {
		t.Fatalf("code-only workflow must not chain later stages, got %+v", template.Workflow.Edges)
	}
	if preview := template.Workflow.Preview; preview != nil && preview.Enabled {
		t.Fatalf("code-only workflow must not enable preview builds, got %+v", preview)
	}
	for _, node := range template.Workflow.Nodes {
		lower := strings.ToLower(node.ID + " " + node.Name)
		if strings.Contains(lower, "build") || strings.Contains(lower, "preview") || node.ID == "mr" || node.ID == "deliver" || node.ID == "accept" {
			t.Fatalf("code-only workflow must not include build/MR/delivery nodes, got %+v", node)
		}
		if node.AgentID != "code-only-implement" {
			t.Fatalf("implement node role = %q", node.AgentID)
		}
	}
	if len(template.Agents) != 1 {
		t.Fatalf("code-only workflow agents = %d", len(template.Agents))
	}
	agent := template.Agents[0]
	if err := domain.ValidateVerificationGates(agent.Verification); err != nil {
		t.Fatal(err)
	}
	prompt := agent.Prompt
	for _, want := range []string{"{{input}}", "本轮工作分支", "git commit", "git push", "不构建", "不得创建 MR/PR", "修改范围"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("code-only prompt missing %q", want)
		}
	}
	if !strings.Contains(prompt, "不要运行构建") {
		t.Errorf("code-only prompt must forbid builds: %q", prompt)
	}
	gates := map[string]domain.VerificationGate{}
	for _, gate := range agent.Verification {
		gates[gate.ID] = gate
	}
	if _, ok := gates["edit-scope"]; !ok {
		t.Fatal("code-only role needs the edit-scope gate")
	}
	branchGate, ok := gates["work-branch-committed"]
	if !ok {
		t.Fatal("code-only role needs the work-branch-committed gate")
	}
	if branchGate.Mode != "command" || branchGate.ExecutionScope != "run" || len(branchGate.Commands) != 1 {
		t.Fatalf("work branch gate = %+v", branchGate)
	}
	checkCodeOnlyWorkBranchGate(t, branchGate.Commands[0])
}

func checkCodeOnlyWorkBranchGate(t *testing.T, gate string) {
	t.Helper()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	workspace := t.TempDir()
	passes := func(manifest string) bool {
		t.Helper()
		cmd := exec.Command("sh", "-lc", gate)
		cmd.Dir = workspace
		cmd.Env = append(os.Environ(), "AGENTFLOW_WORK_BRANCHES="+manifest)
		return cmd.Run() == nil
	}
	if !passes("") {
		t.Fatal("a run without repositories must pass")
	}
	repo := filepath.Join(workspace, "app")
	git(workspace, "init", "-q", repo)
	write(filepath.Join(repo, "a.txt"), "a\n")
	git(repo, "add", ".")
	git(repo, "commit", "-qm", "init")
	baseline := git(repo, "rev-parse", "HEAD")
	git(repo, "checkout", "-qb", "work")
	write(filepath.Join(repo, ".git", "agentflow-baseline"), baseline+"\n")
	manifest := "app\twork\tmain"

	if !passes(manifest) {
		t.Fatal("an untouched checkout on the work branch must pass")
	}
	write(filepath.Join(repo, "a.txt"), "changed\n")
	if passes(manifest) {
		t.Fatal("uncommitted changes must block")
	}
	git(repo, "add", "a.txt")
	git(repo, "commit", "-qm", "change")
	if !passes(manifest) {
		t.Fatal("a commit on the run work branch must pass without pushing")
	}
	git(repo, "checkout", "-q", "main")
	if passes(manifest) {
		t.Fatal("a checkout outside the run work branch must block")
	}
	git(repo, "checkout", "-q", "work")
	write(filepath.Join(repo, "later.txt"), "later\n")
	git(repo, "add", ".")
	git(repo, "commit", "-qm", "later")
	if !passes(manifest) {
		t.Fatal("additional local commits on the work branch must still pass")
	}
	git(repo, "checkout", "-q", "--detach", "HEAD")
	if passes(manifest) {
		t.Fatal("a detached HEAD must not be accepted as the work branch")
	}
	git(repo, "checkout", "-q", "work")
	write(filepath.Join(repo, ".agentflow", "state"), "ignored\n")
	if !passes(manifest) {
		t.Fatal(".agentflow state must be ignored")
	}
}
