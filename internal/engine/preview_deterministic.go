package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/locale"
	"agentflow/internal/preview"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
)

const deterministicPreviewTimeout = 15 * time.Minute

const deterministicPreviewTailLimit = 6000

// runDeterministicPreviewBuild installs dependencies and runs the project's
// production build without invoking a model. It starts the build as a detached
// process group and records its job so a worker restart can reattach to the
// running build or reuse a completed result. It returns ok=false with a short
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
	attempt := 1
	if nr := current.Nodes[node.ID]; nr != nil && nr.Attempt > 0 {
		attempt = nr.Attempt
	}
	invocationKey := fmt.Sprintf("%s:%s:%d", current.ID, node.ID, attempt)
	if job, ok := e.repo.BuildJob(current.ID, node.ID, attempt); ok && job.InvocationKey == invocationKey {
		if summary, ok, note, handled := e.reuseBuildJob(ctx, job, workspace, plan, lang, sink, current, node); handled {
			return summary, ok, note
		}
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
	releaseSlot, slotErr := e.acquireExecutionSlot(ctx, execKindBuild, current.ID, node.ID, attempt, 1)
	if slotErr != nil {
		return "", false, ""
	}
	defer releaseSlot()

	jobDir := ""
	if e.sandboxes != nil && strings.TrimSpace(e.sandboxes.Root()) != "" {
		sum := sha256.Sum256([]byte(current.ID + "\x00" + node.ID + "\x00" + fmt.Sprintf("%d", attempt)))
		jobDir = filepath.Join(e.sandboxes.Root(), ".loopforge-build-jobs", hex.EncodeToString(sum[:10]))
	}
	spec := runtime.CommandSpec{
		Argv:            []string{"sh", "-lc", plan.Script},
		Provider:        "preview-build",
		OwnProcessGroup: true,
	}
	for rebuild := 0; rebuild < 2; rebuild++ {
		if jobDir == "" {
			return e.runBuildSynchronously(ctx, sb, current, node, attempt, invocationKey, plan, spec, sink, lang)
		}
		_ = os.RemoveAll(jobDir)
		start, startErr := sb.StartDetached(ctx, spec, jobDir)
		if startErr != nil {
			if errors.Is(startErr, runtime.ErrDetachedUnsupported) {
				return e.runBuildSynchronously(ctx, sb, current, node, attempt, invocationKey, plan, spec, sink, lang)
			}
			job := repo.BuildJob{
				ID: repo.BuildJobIDFor(current.ID, node.ID, attempt), RunID: current.ID, NodeID: node.ID, Attempt: attempt,
				InvocationKey: invocationKey, Status: repo.BuildJobFailed, Workspace: workspace,
				Error: startErr.Error(), FailureKind: classifyBuildFailure(startErr.Error()),
			}
			_ = e.repo.SaveBuildJob(job)
			note := deterministicFailureNote(startErr, "")
			e.observe(current.ID, node.ID, domain.TelemetryEvent{Category: "preview", Name: "preview.build.auto_failed", Phase: "finish", Level: "error", Message: lang.Text("自动构建失败，转由模型修复：", "Automatic build failed; falling back to the model: ") + firstLine(note)})
			return "", false, note
		}
		now := time.Now().UTC()
		job := repo.BuildJob{
			ID: repo.BuildJobIDFor(current.ID, node.ID, attempt), RunID: current.ID, NodeID: node.ID, Attempt: attempt,
			InvocationKey: invocationKey, Status: repo.BuildJobRunning, Stage: "build",
			Activity: lang.Text("自动构建前端静态站点", "Building frontend preview automatically"),
			Workspace: workspace, LogPath: start.LogPath, StatusPath: start.StatusPath, ScriptPath: start.ScriptPath,
			PID: start.PID, PGID: start.PGID, Detached: true, StartedAt: &now,
		}
		_ = e.repo.SaveBuildJob(job)
		e.observe(current.ID, node.ID, domain.TelemetryEvent{
			Category: "preview", Name: "preview.build.detached", Phase: "start",
			Message: fmt.Sprintf("已启动独立构建进程（pid=%d），服务重启后仍可继续", start.PID),
			Attributes: map[string]any{"jobId": job.ID, "pid": start.PID},
		})
		summary, ok, note, lost := e.monitorBuildJob(ctx, sb, current, node, attempt, invocationKey, plan, job, sink, lang)
		if lost && ctx.Err() == nil {
			e.observe(current.ID, node.ID, domain.TelemetryEvent{
				Category: "preview", Name: "preview.build.restart", Phase: "progress", Level: "warn",
				Message: "独立构建进程已消失且未写入退出状态，重新启动构建",
			})
			continue
		}
		return summary, ok, note
	}
	note := "preview build process exited without recording its status"
	return "", false, note
}

func (e *Engine) reuseBuildJob(ctx context.Context, job repo.BuildJob, workspace string, plan *preview.DeterministicBuild, lang locale.Language, sink runtime.EventSink, current domain.Run, node domain.WorkflowNode) (summary string, ok bool, note string, handled bool) {
	switch job.Status {
	case repo.BuildJobSucceeded:
		if deterministicTargetsPresent(workspace, plan) {
			summary := job.Summary
			if strings.TrimSpace(summary) == "" {
				summary = deterministicPreviewSummary(plan, lang)
			}
			e.observe(current.ID, node.ID, domain.TelemetryEvent{
				Category: "preview", Name: "preview.build.reused", Phase: "finish",
				Message: "复用已完成的独立构建结果，未重新执行构建",
				Attributes: map[string]any{"jobId": job.ID},
			})
			return summary, true, "", true
		}
	case repo.BuildJobRunning:
		if code, ok := runtime.DetachedExitCode(job.StatusPath); ok {
			summary, ok, note := e.finishBuildJob(job, code, plan, lang, current, node, sink)
			return summary, ok, note, true
		}
		if job.Detached && runtime.DetachedProcessAlive(job.PID, job.PGID, job.ScriptPath) {
			e.observe(current.ID, node.ID, domain.TelemetryEvent{
				Category: "preview", Name: "preview.build.attached", Phase: "progress",
				Message: fmt.Sprintf("已接管仍在运行的独立构建进程（pid=%d）", job.PID),
				Attributes: map[string]any{"jobId": job.ID, "pid": job.PID},
			})
			releaseSlot, slotErr := e.acquireExecutionSlot(ctx, execKindBuild, current.ID, node.ID, job.Attempt, 1)
			if slotErr != nil {
				return "", false, "", true
			}
			defer releaseSlot()
			summary, ok, note, _ := e.monitorBuildJob(ctx, nil, current, node, job.Attempt, job.InvocationKey, plan, job, sink, lang)
			return summary, ok, note, ctx.Err() == nil
		}
		job.Status = repo.BuildJobLost
		job.Error = "独立构建进程已退出且未写入状态"
		_ = e.repo.SaveBuildJob(job)
	}
	return "", false, "", false
}

func deterministicTargetsPresent(workspace string, plan *preview.DeterministicBuild) bool {
	for _, target := range plan.Targets {
		entry := filepath.Join(workspace, filepath.FromSlash(target.OutputDir), filepath.FromSlash(target.EntryFile))
		info, err := os.Stat(entry)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

func deterministicPreviewSummary(plan *preview.DeterministicBuild, lang locale.Language) string {
	var summary strings.Builder
	summary.WriteString(lang.Text("# 前端预览构建\n\n", "# Frontend preview build\n\n"))
	summary.WriteString(lang.Text("- 构建方式：自动构建（无需模型）\n", "- Build mode: automatic (no model call)\n"))
	for _, target := range plan.Targets {
		fmt.Fprintf(&summary, lang.Text("- 工程 `%s` → `%s/%s`\n", "- Project `%s` → `%s/%s`\n"), target.RepoDir, target.OutputDir, target.EntryFile)
	}
	summary.WriteString("\n")
	return summary.String()
}

func (e *Engine) monitorBuildJob(ctx context.Context, sb *runEnvironment, current domain.Run, node domain.WorkflowNode, attempt int, invocationKey string, plan *preview.DeterministicBuild, job repo.BuildJob, sink runtime.EventSink, lang locale.Language) (summary string, ok bool, note string, lost bool) {
	deadline := time.Now().Add(deterministicPreviewTimeout)
	if job.StartedAt != nil && !job.StartedAt.IsZero() {
		deadline = job.StartedAt.Add(deterministicPreviewTimeout)
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	lastSave := time.Now()
	dirty := false
	failWith := func(code int, reason string) (string, bool, string, bool) {
		e.readBuildJobLog(&job, sink, current, node)
		note := deterministicFailureNote(fmt.Errorf("preview build exited with status %d: %s", code, reason), job.OutputTail)
		kind := classifyBuildFailure(job.OutputTail + "\n" + reason)
		if kind != "" {
			note += "\n" + buildFailureKindLabel(kind)
		}
		now := time.Now().UTC()
		job.Status = repo.BuildJobFailed
		job.ExitCode = code
		job.Error = firstLine(note)
		job.FailureKind = kind
		job.FinishedAt = &now
		_ = e.repo.SaveBuildJob(job)
		e.updateRun(current.ID, func(r *domain.Run) {
			if nr := r.Nodes[node.ID]; nr != nil {
				nr.Activity = ""
			}
		})
		e.observe(current.ID, node.ID, domain.TelemetryEvent{
			Category: "preview", Name: "preview.build.auto_failed", Phase: "finish", Level: "error",
			Message: lang.Text("自动构建失败，转由模型修复：", "Automatic build failed; falling back to the model: ") + buildFailureKindLabel(kind) + " " + firstLine(reason),
			Attributes: map[string]any{"jobId": job.ID, "exitCode": code, "failureKind": kind},
		})
		return "", false, note, false
	}
	for {
		e.readBuildJobLog(&job, sink, current, node)
		if code, ok := runtime.DetachedExitCode(job.StatusPath); ok {
			job.ExitCode = code
			if code == 0 {
				if !deterministicTargetsPresent(job.Workspace, plan) {
					now := time.Now().UTC()
					job.Status = repo.BuildJobFailed
					job.Error = "preview entry missing after automatic build"
					job.FailureKind = "code"
					job.FinishedAt = &now
					_ = e.repo.SaveBuildJob(job)
					e.updateRun(current.ID, func(r *domain.Run) {
						if nr := r.Nodes[node.ID]; nr != nil {
							nr.Activity = ""
						}
					})
					return "", false, job.Error, false
				}
				summary := deterministicPreviewSummary(plan, lang)
				now := time.Now().UTC()
				job.Status = repo.BuildJobSucceeded
				job.Summary = summary
				job.Error = ""
				job.FinishedAt = &now
				_ = e.repo.SaveBuildJob(job)
				e.updateRun(current.ID, func(r *domain.Run) {
					if nr := r.Nodes[node.ID]; nr != nil {
						nr.Activity = ""
					}
				})
				e.observe(current.ID, node.ID, domain.TelemetryEvent{
					Category: "preview", Name: "preview.build.auto_succeeded", Phase: "finish",
					Message: lang.Text("自动构建前端预览成功", "Automatic frontend preview build succeeded"),
					Attributes: map[string]any{"jobId": job.ID, "pid": job.PID, "detached": job.Detached},
				})
				return summary, true, "", false
			}
			return failWith(code, "build command failed")
		}
		if !runtime.DetachedProcessAlive(job.PID, job.PGID, job.ScriptPath) {
			// Give the wrapper a brief chance to finish writing status after
			// the process exits before treating it as lost.
			time.Sleep(120 * time.Millisecond)
			if code, ok := runtime.DetachedExitCode(job.StatusPath); ok {
				job.ExitCode = code
				if code == 0 {
					continue
				}
				return failWith(code, "build command failed")
			}
			e.readBuildJobLog(&job, sink, current, node)
			now := time.Now().UTC()
			job.Status = repo.BuildJobLost
			job.Error = "detached build process exited without a status file"
			job.FinishedAt = &now
			_ = e.repo.SaveBuildJob(job)
			return "", false, "", true
		}
		if dirty && time.Since(lastSave) > time.Second {
			_ = e.repo.SaveBuildJob(job)
			lastSave = time.Now()
			dirty = false
		}
		if time.Now().After(deadline) {
			runtime.KillDetached(job.PID, job.PGID)
			return failWith(-1, "timed out after 15m")
		}
		select {
		case <-ctx.Done():
			// A worker drain or restart leaves the detached build running so
			// the next worker can attach to it. A cancelled or paused run stops
			// the detached process instead of letting it finish unowned.
			_ = e.repo.SaveBuildJob(job)
			if cur, ok := e.repo.RunState(current.ID); ok && (domain.TerminalRunStatus(cur.Status) || cur.CancelRequested || cur.PauseRequested) {
				runtime.KillDetached(job.PID, job.PGID)
				now := time.Now().UTC()
				job.Status = repo.BuildJobLost
				job.Error = "run cancelled or paused; detached build stopped"
				job.FinishedAt = &now
				_ = e.repo.SaveBuildJob(job)
			}
			return "", false, "", false
		case <-ticker.C:
		}
	}
}

func (e *Engine) readBuildJobLog(job *repo.BuildJob, sink runtime.EventSink, current domain.Run, node domain.WorkflowNode) {
	if job == nil || strings.TrimSpace(job.LogPath) == "" {
		return
	}
	f, err := os.Open(job.LogPath)
	if err != nil {
		return
	}
	defer f.Close()
	if job.LogOffset > 0 {
		if _, err := f.Seek(job.LogOffset, io.SeekStart); err != nil {
			return
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, 512*1024))
	if err != nil || len(data) == 0 {
		return
	}
	idx := strings.LastIndexByte(string(data), '\n')
	if idx < 0 {
		return
	}
	chunk := data[:idx+1]
	job.LogOffset += int64(len(chunk))
	lines := strings.Split(strings.TrimSuffix(string(chunk), "\n"), "\n")
	activity := ""
	for _, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		if sink != nil {
			sink(domain.TelemetryEvent{Category: "process", Name: "process.stdout", Phase: "progress", Level: "info", Message: line})
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[preview] ") {
			stage := strings.TrimSpace(strings.TrimPrefix(trimmed, "[preview] "))
			if stage != "" {
				activity = stage
				job.Stage = stage
				job.Activity = stage
			}
		}
		job.OutputTail += line + "\n"
	}
	if len(job.OutputTail) > deterministicPreviewTailLimit {
		job.OutputTail = job.OutputTail[len(job.OutputTail)-deterministicPreviewTailLimit:]
	}
	if activity != "" {
		e.updateRun(current.ID, func(r *domain.Run) {
			if nr := r.Nodes[node.ID]; nr != nil {
				nr.Activity = activity
			}
		})
	}
}

func (e *Engine) finishBuildJob(job repo.BuildJob, code int, plan *preview.DeterministicBuild, lang locale.Language, current domain.Run, node domain.WorkflowNode, sink runtime.EventSink) (string, bool, string) {
	e.readBuildJobLog(&job, sink, current, node)
	if code != 0 {
		note := deterministicFailureNote(fmt.Errorf("preview build exited with status %d", code), job.OutputTail)
		now := time.Now().UTC()
		job.Status = repo.BuildJobFailed
		job.ExitCode = code
		job.Error = firstLine(note)
		job.FailureKind = classifyBuildFailure(job.OutputTail)
		if job.FailureKind != "" {
			note += "\n" + buildFailureKindLabel(job.FailureKind)
		}
		job.FinishedAt = &now
		_ = e.repo.SaveBuildJob(job)
		e.updateRun(current.ID, func(r *domain.Run) {
			if nr := r.Nodes[node.ID]; nr != nil {
				nr.Activity = ""
			}
		})
		e.observe(current.ID, node.ID, domain.TelemetryEvent{
			Category: "preview", Name: "preview.build.auto_failed", Phase: "finish", Level: "error",
			Message: lang.Text("自动构建失败，转由模型修复：", "Automatic build failed; falling back to the model: ") + firstLine(note),
			Attributes: map[string]any{"jobId": job.ID, "failureKind": job.FailureKind},
		})
		return "", false, note
	}
	if !deterministicTargetsPresent(job.Workspace, plan) {
		now := time.Now().UTC()
		note := "preview entry missing after automatic build"
		job.Status = repo.BuildJobFailed
		job.Error = note
		job.ExitCode = 0
		job.FailureKind = "code"
		job.FinishedAt = &now
		_ = e.repo.SaveBuildJob(job)
		return "", false, note
	}
	summary := deterministicPreviewSummary(plan, lang)
	now := time.Now().UTC()
	job.Status = repo.BuildJobSucceeded
	job.ExitCode = 0
	job.Summary = summary
	job.Error = ""
	job.FinishedAt = &now
	_ = e.repo.SaveBuildJob(job)
	e.updateRun(current.ID, func(r *domain.Run) {
		if nr := r.Nodes[node.ID]; nr != nil {
			nr.Activity = ""
		}
	})
	e.observe(current.ID, node.ID, domain.TelemetryEvent{
		Category: "preview", Name: "preview.build.auto_succeeded", Phase: "finish",
		Message: lang.Text("自动构建前端预览成功", "Automatic frontend preview build succeeded"),
		Attributes: map[string]any{"jobId": job.ID, "pid": job.PID, "detached": job.Detached},
	})
	return summary, true, ""
}

func (e *Engine) runBuildSynchronously(ctx context.Context, sb *runEnvironment, current domain.Run, node domain.WorkflowNode, attempt int, invocationKey string, plan *preview.DeterministicBuild, spec runtime.CommandSpec, sink runtime.EventSink, lang locale.Language) (string, bool, string) {
	workspace := sb.Workspace()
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
	output, execErr := sb.Exec(buildCtx, spec, stageSink)
	now := time.Now().UTC()
	job := repo.BuildJob{
		ID: repo.BuildJobIDFor(current.ID, node.ID, attempt), RunID: current.ID, NodeID: node.ID, Attempt: attempt,
		InvocationKey: invocationKey, Workspace: workspace, StartedAt: &now, FinishedAt: &now,
		OutputTail: truncateTail(output, deterministicPreviewTailLimit), Detached: false,
	}
	if execErr != nil {
		note := deterministicFailureNote(execErr, output)
		job.Status = repo.BuildJobFailed
		job.Error = firstLine(note)
		job.FailureKind = classifyBuildFailure(output)
		if job.FailureKind != "" {
			note += "\n" + buildFailureKindLabel(job.FailureKind)
		}
		_ = e.repo.SaveBuildJob(job)
		e.observe(current.ID, node.ID, domain.TelemetryEvent{
			Category: "preview", Name: "preview.build.auto_failed", Phase: "finish", Level: "error",
			Message: lang.Text("自动构建失败，转由模型修复：", "Automatic build failed; falling back to the model: ") + firstLine(note),
			Attributes: map[string]any{"jobId": job.ID, "failureKind": job.FailureKind},
		})
		return "", false, note
	}
	if !deterministicTargetsPresent(workspace, plan) {
		note := "preview entry missing after automatic build"
		job.Status = repo.BuildJobFailed
		job.Error = note
		job.FailureKind = "code"
		_ = e.repo.SaveBuildJob(job)
		e.observe(current.ID, node.ID, domain.TelemetryEvent{Category: "preview", Name: "preview.build.auto_failed", Phase: "finish", Level: "error", Message: note})
		return "", false, note
	}
	summary := deterministicPreviewSummary(plan, lang)
	job.Status = repo.BuildJobSucceeded
	job.Summary = summary
	_ = e.repo.SaveBuildJob(job)
	e.updateRun(current.ID, func(r *domain.Run) {
		if nr := r.Nodes[node.ID]; nr != nil {
			nr.Activity = ""
		}
	})
	e.observe(current.ID, node.ID, domain.TelemetryEvent{
		Category: "preview", Name: "preview.build.auto_succeeded", Phase: "finish",
		Message: lang.Text("自动构建前端预览成功", "Automatic frontend preview build succeeded"),
		Attributes: map[string]any{"jobId": job.ID, "detached": false},
	})
	return summary, true, ""
}

func truncateTail(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) > limit {
		text = text[len(text)-limit:]
	}
	return text
}

// classifyBuildFailure tells the operator whether a failed automatic build is
// an environment, dependency or code problem instead of leaving them to read
// the raw log.
func classifyBuildFailure(output string) string {
	lower := strings.ToLower(output)
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(lower, word) {
				return true
			}
		}
		return false
	}
	switch {
	case has("npm err!", "eresolve", "peer dep", "yarn error", "pnpm err", "failed to fetch", "etimedout", "econnreset", "eai_again", "registry error", "could not resolve", "no matching version", "package not found"):
		return "dependency"
	case has("command not found", "not found in path", "permission denied", "eacces", "enoent", "no such file or directory", "enomem", "out of memory", "killed", "network is unreachable", "can't create", "cannot open display"):
		return "environment"
	case has("error ts", "syntaxerror", "typeerror", "referenceerror", "unexpected token", "failed to compile", "build failed", "module not found", "cannot find module", "is not defined", "could not resolve entry"):
		return "code"
	default:
		return "unknown"
	}
}

func buildFailureKindLabel(kind string) string {
	switch kind {
	case "dependency":
		return "构建失败分类：依赖问题（检查包源、版本冲突或安装缓存）"
	case "environment":
		return "构建失败分类：环境问题（检查运行环境、权限或磁盘资源）"
	case "code":
		return "构建失败分类：代码问题（检查构建报错位置）"
	case "":
		return ""
	default:
		return "构建失败分类：待查明（日志未命中已知模式）"
	}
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
