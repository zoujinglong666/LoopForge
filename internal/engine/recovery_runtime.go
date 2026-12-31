package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

const (
	execKindAI    = "ai"
	execKindBuild = "build"
)

func executionSlotLimit(kind string) int {
	name, fallback := "LOOPFORGE_MAX_CONCURRENT_AI", 4
	if kind == execKindBuild {
		name, fallback = "LOOPFORGE_MAX_CONCURRENT_BUILDS", 2
	}
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

// acquireExecutionSlot takes one bounded execution slot. While the quota is
// full the node activity shows the queue position (active/limit) so the run
// detail exposes backpressure instead of looking stuck.
func (e *Engine) acquireExecutionSlot(ctx context.Context, kind, runID, nodeID string, attempt, seq int) (func(), error) {
	limit := executionSlotLimit(kind)
	ttl := 2 * time.Hour
	id := fmt.Sprintf("%s:%s:%s:%s:%d:%d", kind, e.instanceID, runID, nodeID, attempt, seq)
	label := "AI 执行"
	if kind == execKindBuild {
		label = "构建"
	}
	queued := false
	for {
		ok, active, err := e.repo.AcquireExecSlot(kind, limit, id, e.instanceID, runID, nodeID, ttl)
		if err != nil {
			return nil, err
		}
		if ok {
			if queued {
				e.observe(runID, nodeID, domain.TelemetryEvent{
					Category: "orchestration", Name: "exec.slot.acquired", Phase: "finish",
					Message: fmt.Sprintf("%s已获得并发名额（%d/%d）", label, active, limit),
				})
				e.updateRun(runID, func(r *domain.Run) {
					if nr := r.Nodes[nodeID]; nr != nil && strings.Contains(nr.Activity, "排队等待") {
						nr.Activity = ""
					}
				})
			}
			released := false
			return func() {
				if released {
					return
				}
				released = true
				_ = e.repo.ReleaseExecSlot(kind, id)
			}, nil
		}
		if !queued {
			queued = true
			message := fmt.Sprintf("排队等待%s并发配额（%d/%d）", label, active, limit)
			e.observe(runID, nodeID, domain.TelemetryEvent{
				Category: "orchestration", Name: "exec.slot.queued", Phase: "progress", Level: "warn",
				Message: message, Attributes: map[string]any{"kind": kind, "active": active, "limit": limit},
			})
			e.updateRun(runID, func(r *domain.Run) {
				if nr := r.Nodes[nodeID]; nr != nil && nr.Status == "running" {
					nr.Activity = message
					e.event(r, nodeID, "exec.queued", message)
				}
			})
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
	}
}

// aiCheckpointKey returns the deterministic invocation checkpoint key for one
// model call. The engine re-reads it after a process restart to reuse a
// completed result instead of running the model again.
func aiCheckpointKey(run domain.Run, nodeID string, attempt, seq int) string {
	key := fmt.Sprintf("%s-%d-%d", nodeControlKey(run, nodeID), attempt, seq)
	if len(key) <= 190 {
		return key
	}
	// Keep the primary key bounded for MySQL utf8mb4 indexes.
	return key[:190]
}

func checkpointGateResult(workspace, submitPath string) *domain.GateResult {
	if strings.TrimSpace(workspace) == "" || strings.TrimSpace(submitPath) == "" {
		return nil
	}
	raw, err := os.ReadFile(workspace + string(os.PathSeparator) + strings.ReplaceAll(submitPath, "/", string(os.PathSeparator)))
	if err != nil {
		return nil
	}
	var gate domain.GateResult
	if err := json.Unmarshal(raw, &gate); err != nil {
		return nil
	}
	if strings.TrimSpace(gate.Decision) == "" {
		return nil
	}
	return &gate
}

// restoreCheckpointOutput writes a reused gate result where the normal post-call
// flow reads it, so the rest of the node pipeline stays unchanged.
func restoreCheckpointGateResult(workspace, submitPath string, gate *domain.GateResult) error {
	if gate == nil || strings.TrimSpace(workspace) == "" || strings.TrimSpace(submitPath) == "" {
		return nil
	}
	target := workspace + string(os.PathSeparator) + strings.ReplaceAll(submitPath, "/", string(os.PathSeparator))
	if err := os.MkdirAll(dirOf(target), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(gate)
	if err != nil {
		return err
	}
	return os.WriteFile(target, raw, 0o600)
}

func dirOf(path string) string {
	idx := strings.LastIndexAny(path, `/\`)
	if idx <= 0 {
		return "."
	}
	return path[:idx]
}

func saveNodeInvocation(e *Engine, runID, nodeID string, attempt, seq int, invocationID, output, sessionID string, gate *domain.GateResult) {
	if e == nil || e.repo == nil {
		return
	}
	_ = e.repo.SaveNodeInvocation(repo.NodeInvocation{
		ID: invocationID, RunID: runID, NodeID: nodeID, Attempt: attempt, Seq: seq,
		Output: output, SessionID: sessionID, GateResult: gate,
	})
}
