package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agentflow/internal/domain"
)

const referenceMountRoot = ".agentflow/reference"

func validateReferenceMount(mount domain.ReferenceMount) error {
	name := strings.TrimSpace(mount.Name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("只读参考代码挂载名无效：%q", mount.Name)
	}
	source := strings.TrimSpace(mount.HostPath)
	if source == "" || !filepath.IsAbs(source) {
		return fmt.Errorf("只读参考代码必须是本机绝对路径：%q", mount.HostPath)
	}
	return nil
}

func referenceMountTarget(workspace string, mount domain.ReferenceMount) string {
	return filepath.Join(workspace, filepath.FromSlash(referenceMountRoot), mount.Name)
}

func prepareReferenceMountDirs(workspace string, mounts []domain.ReferenceMount) error {
	if len(mounts) == 0 {
		return nil
	}
	root := filepath.Join(workspace, filepath.FromSlash(referenceMountRoot))
	if err := os.RemoveAll(root); err != nil {
		return fmt.Errorf("准备只读参考目录失败：%w", err)
	}
	for _, mount := range mounts {
		if err := validateReferenceMount(mount); err != nil {
			return err
		}
		info, err := os.Stat(mount.HostPath)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("只读参考代码路径不存在或不是目录：%s", mount.HostPath)
		}
		if err := os.MkdirAll(referenceMountTarget(workspace, mount), 0o700); err != nil {
			return fmt.Errorf("准备只读参考目录失败：%w", err)
		}
	}
	return nil
}

func ensureReferenceMountTargets(workspace string, mounts []domain.ReferenceMount) error {
	for _, mount := range mounts {
		if err := validateReferenceMount(mount); err != nil {
			return err
		}
		if err := os.MkdirAll(referenceMountTarget(workspace, mount), 0o700); err != nil {
			return fmt.Errorf("准备只读参考目录失败：%w", err)
		}
	}
	return nil
}

func bwrapReferenceMountArgs(workspace string, mounts []domain.ReferenceMount) ([]string, error) {
	if len(mounts) == 0 {
		return nil, nil
	}
	if err := ensureReferenceMountTargets(workspace, mounts); err != nil {
		return nil, err
	}
	args := make([]string, 0, len(mounts)*3)
	for _, mount := range mounts {
		args = append(args, "--ro-bind", mount.HostPath, referenceMountTarget(workspace, mount))
	}
	return args, nil
}

func dockerReferenceMountArgs(mounts []domain.ReferenceMount) ([]string, error) {
	if len(mounts) == 0 {
		return nil, nil
	}
	args := make([]string, 0, len(mounts)*2)
	for _, mount := range mounts {
		if err := validateReferenceMount(mount); err != nil {
			return nil, err
		}
		target := "/workspace/" + referenceMountRoot + "/" + mount.Name
		args = append(args, "--mount", "type=bind,src="+mount.HostPath+",dst="+target+",readonly")
	}
	return args, nil
}
