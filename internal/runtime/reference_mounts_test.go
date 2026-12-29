package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestReferenceMountArgsForBwrapAndDocker(t *testing.T) {
	workspace := t.TempDir()
	backend := filepath.Join(t.TempDir(), "backend")
	if err := os.MkdirAll(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	mounts := []domain.ReferenceMount{{Name: "backend", HostPath: backend}}
	args, err := bwrapArgsCommand(workspace, SandboxRequirements{ReferenceMounts: mounts})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, "\n")
	target := filepath.Join(workspace, ".agentflow", "reference", "backend")
	if !strings.Contains(joined, "--ro-bind\n"+backend+"\n"+target) {
		t.Fatalf("bwrap args missing read-only reference bind:\n%s", joined)
	}
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		t.Fatalf("reference target dir missing: %v", err)
	}
	dockerArgs, err := dockerReferenceMountArgs(mounts)
	if err != nil {
		t.Fatal(err)
	}
	dockerJoined := strings.Join(dockerArgs, " ")
	if !strings.Contains(dockerJoined, "type=bind,src="+backend+",dst=/workspace/.agentflow/reference/backend,readonly") {
		t.Fatalf("docker args = %q", dockerJoined)
	}
	if _, err := createProcessSandbox("seatbelt", "linux", "Linux", "sh", "id", workspace, domain.SandboxProfile{}, SandboxRequirements{ReferenceMounts: mounts}); err == nil {
		t.Fatal("non-bwrap process sandbox accepted reference mounts")
	}
}
