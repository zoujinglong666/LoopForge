package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/runtime"
)

type requirementSnapshotContextKey struct{}

// WithRequirementSnapshot attaches the frozen requirement snapshot to a run
// admission request.
func WithRequirementSnapshot(ctx context.Context, snapshot *domain.RunRequirementSnapshot) context.Context {
	if snapshot == nil {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requirementSnapshotContextKey{}, snapshot)
}

func requirementSnapshotFromContext(ctx context.Context) *domain.RunRequirementSnapshot {
	if ctx == nil {
		return nil
	}
	snapshot, _ := ctx.Value(requirementSnapshotContextKey{}).(*domain.RunRequirementSnapshot)
	return snapshot
}

func materializeRequirementSnapshot(workspace string, snapshot *domain.RunRequirementSnapshot) error {
	if snapshot == nil || strings.TrimSpace(snapshot.Markdown) == "" {
		return nil
	}
	rel := domain.RequirementInputRelPath
	target := filepath.Join(workspace, filepath.FromSlash(rel))
	if _, err := os.Stat(target); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	data := []byte(snapshot.Markdown)
	if err := runtime.WriteArtifactInput(workspace, rel, sha256Hex(data), strings.NewReader(string(data))); err != nil {
		return fmt.Errorf("写入需求快照文件失败：%w", err)
	}
	return nil
}
