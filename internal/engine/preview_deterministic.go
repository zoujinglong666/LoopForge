package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/locale"
	"agentflow/internal/preview"
	"agentflow/internal/runtime"
)

const deterministicPreviewTimeout = 15 * time.Minute

const deterministicPreviewTailLimit = 6000

// runDeterministicPreviewBuild installs dependencies and runs the project's
// production build without invoking a model. It returns ok=false with a short
// failure note when the deterministic path cannot be used; the caller then
// falls back to the preview Agent with that note as repair context.
func (e *Engine) runDeterministicPreviewBuild(ctx context.Context, sb *runEnvironment, current domain.Run, node domain.WorkflowNode, contract *domain.PreviewContract, repositoryPreview *domain.RepositoryPreviewBuild, sink runtime.EventSink, lang locale.Language) (string, bool, string) {
	workspace := sb.Workspace()
	if strings.TrimSpace(workspace) == "" {
		return "", false, ""
	}
	recipeCacheDir := ""
	if e.sandboxes != nil {
		if root := strings.TrimSpace(e.sandboxes.Root()); root != "" {
			recipeCacheDir = filepath.Join(root, ".loopforge-build-cache", "recipes")
		}
	}
	plan, err := preview.DeterministicPlanForRunWithRecipeCache(workspace, current, contract, repositoryPreview, recipeCacheDir)
	if err != nil {
		if errors.Is(err, preview.ErrDeterministicUnsupported) {
			e.observe(current.ID, node.ID, domain.TelemetryEvent{Category: "preview", Name: "preview.build.auto_skipped", Phase: "finish", Message: err.Error()})
			return "", false, err.Error()
		}
		return "", false, err.Error()
	}
	if len(plan.Targets) == 0 {
		return "", false, ""
	}
	e.observe(current.ID, node.ID, domain.TelemetryEvent{
		Category: "preview", Name: "preview.build.auto", Phase: "start",
		Message: fmt.Sprintf(lang.Text("自动构建前端预览（%d 个前端工程，不调用模型）", "Building frontend preview automatically (%d frontend projects, no model call)"), len(plan.Targets)),
	})
	e.updateRun(current.ID, func(r *domain.Run) {
		if nr := r.Nodes[node.ID]; nr != nil {
			nr.Activity = lang.Text("自动构建前端静态站点", "Building frontend preview automatically")
		}
	})
	buildCtx, cancel := context.WithTimeout(ctx, deterministicPreviewTimeout)
	defer cancel()
	stageSink := func(event domain.TelemetryEvent) {
		if event.Category == "process" && strings.HasPrefix(strings.TrimSpace(event.Message), "[preview] ") {
			activity := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(event.Message), "[preview] "))
			if activity != "" {
				e.updateRun(current.ID, func(r *domain.Run) {
					if nr := r.Nodes[node.ID]; nr != nil {
						nr.Activity = activity
					}
				})
			}
		}
		sink(event)
	}
	spec := runtime.CommandSpec{
		Argv:            []string{"sh", "-lc", plan.Script},
		Provider:        "preview-build",
		OwnProcessGroup: true,
	}
	output, execErr := sb.Exec(buildCtx, spec, stageSink)
	if execErr != nil {
		note := deterministicFailureNote(execErr, output)
		e.observe(current.ID, node.ID, domain.TelemetryEvent{
			Category: "preview", Name: "preview.build.auto_failed", Phase: "finish", Level: "error",
			Message: lang.Text("自动构建失败，转由模型修复：", "Automatic build failed; falling back to the model: ") + firstLine(note),
		})
		return "", false, note
	}
	for _, target := range plan.Targets {
		entry := filepath.Join(workspace, filepath.FromSlash(target.OutputDir), filepath.FromSlash(target.EntryFile))
		info, statErr := os.Stat(entry)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			note := fmt.Sprintf("preview entry missing after automatic build: %s/%s", target.OutputDir, target.EntryFile)
			e.observe(current.ID, node.ID, domain.TelemetryEvent{
				Category: "preview", Name: "preview.build.auto_failed", Phase: "finish", Level: "error", Message: note,
			})
			return "", false, note
		}
	}
	var summary strings.Builder
	summary.WriteString(lang.Text("# 前端预览构建\n\n", "# Frontend preview build\n\n"))
	summary.WriteString(lang.Text("- 构建方式：自动构建（无需模型）\n", "- Build mode: automatic (no model call)\n"))
	for _, target := range plan.Targets {
		fmt.Fprintf(&summary, lang.Text("- 工程 `%s` → `%s/%s`\n", "- Project `%s` → `%s/%s`\n"), target.RepoDir, target.OutputDir, target.EntryFile)
	}
	summary.WriteString("\n")
	e.updateRun(current.ID, func(r *domain.Run) {
		if nr := r.Nodes[node.ID]; nr != nil {
			nr.Activity = ""
		}
	})
	e.observe(current.ID, node.ID, domain.TelemetryEvent{
		Category: "preview", Name: "preview.build.auto_succeeded", Phase: "finish",
		Message: lang.Text("自动构建前端预览成功", "Automatic frontend preview build succeeded"),
	})
	return summary.String(), true, ""
}

func deterministicFailureNote(err error, output string) string {
	tail := strings.TrimSpace(output)
	if len(tail) > deterministicPreviewTailLimit {
		tail = tail[len(tail)-deterministicPreviewTailLimit:]
	}
	if tail == "" {
		return err.Error()
	}
	return err.Error() + "\n" + tail
}

func firstLine(text string) string {
	if line, _, ok := strings.Cut(strings.TrimSpace(text), "\n"); ok {
		return line
	}
	return strings.TrimSpace(text)
}
