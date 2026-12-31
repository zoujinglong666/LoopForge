package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BuildJob persists the lifecycle of a detached preview build so a worker
// restart can reattach to the surviving process or reuse a completed result.
type BuildJob struct {
	ID            string     `json:"id"`
	RunID         string     `json:"runId"`
	NodeID        string     `json:"nodeId"`
	Attempt       int        `json:"attempt"`
	InvocationKey string     `json:"invocationKey"`
	Status        string     `json:"status"` // running | succeeded | failed | lost
	Stage         string     `json:"stage"`
	Activity      string     `json:"activity"`
	Workspace     string     `json:"workspace"`
	LogPath       string     `json:"logPath"`
	StatusPath    string     `json:"statusPath"`
	ScriptPath    string     `json:"scriptPath"`
	PID           int        `json:"pid"`
	PGID          int        `json:"pgid"`
	LogOffset     int64      `json:"logOffset"`
	OutputTail    string     `json:"outputTail"`
	Output        string     `json:"output,omitempty"`
	Summary       string     `json:"summary,omitempty"`
	Error         string     `json:"error,omitempty"`
	FailureKind   string     `json:"failureKind,omitempty"`
	ExitCode      int        `json:"exitCode"`
	Detached      bool       `json:"detached"`
	StartedAt     *time.Time `json:"startedAt,omitempty"`
	FinishedAt    *time.Time `json:"finishedAt,omitempty"`
	UpdatedAt     *time.Time `json:"updatedAt,omitempty"`
}

const (
	BuildJobRunning   = "running"
	BuildJobSucceeded = "succeeded"
	BuildJobFailed    = "failed"
	BuildJobLost      = "lost"
)

type buildJobRow struct {
	ID            string     `gorm:"column:id;primaryKey;size:128"`
	RunID         string     `gorm:"column:run_id;index:idx_build_jobs_run;size:64"`
	NodeID        string     `gorm:"column:node_id;size:64"`
	InvocationKey string     `gorm:"column:invocation_key;index:idx_build_jobs_key;size:191"`
	Status        string     `gorm:"column:status;index:idx_build_jobs_status;size:32"`
	Payload       []byte     `gorm:"column:payload;type:json"`
	Created       *time.Time `gorm:"column:created_at"`
	Updated       *time.Time `gorm:"column:updated_at"`
}

func (buildJobRow) TableName() string { return "build_jobs" }

func BuildJobIDFor(runID, nodeID string, attempt int) string {
	sum := sha256.Sum256([]byte(runID + "\x00" + nodeID + "\x00" + itoa(attempt)))
	return "bj-" + hex.EncodeToString(sum[:12])
}

func buildJobID(runID, nodeID string, attempt int) string {
	return BuildJobIDFor(runID, nodeID, attempt)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (r *RunsRepo) BuildJob(runID, nodeID string, attempt int) (BuildJob, bool) {
	var row buildJobRow
	if err := r.DB.Where("id = ?", buildJobID(runID, nodeID, attempt)).Take(&row).Error; err != nil {
		return BuildJob{}, false
	}
	var job BuildJob
	if json.Unmarshal(row.Payload, &job) != nil {
		return BuildJob{}, false
	}
	return job, true
}

func (r *RunsRepo) SaveBuildJob(job BuildJob) error {
	if job.ID == "" {
		job.ID = buildJobID(job.RunID, job.NodeID, job.Attempt)
	}
	now := time.Now().UTC()
	job.UpdatedAt = &now
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	row := buildJobRow{
		ID:            job.ID,
		RunID:         job.RunID,
		NodeID:        job.NodeID,
		InvocationKey: job.InvocationKey,
		Status:        job.Status,
		Payload:       payload,
		Updated:       &now,
	}
	result := r.DB.Model(&buildJobRow{}).Where("id = ?", row.ID).Updates(map[string]any{
		"run_id": row.RunID, "node_id": row.NodeID, "invocation_key": row.InvocationKey,
		"status": row.Status, "payload": row.Payload, "updated_at": now,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		row.Created = &now
		return r.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
	}
	return nil
}

func (r *RunsRepo) BuildJobsForRun(runID string) []BuildJob {
	var rows []buildJobRow
	if err := r.DB.Where("run_id = ?", runID).Order("updated_at desc").Find(&rows).Error; err != nil {
		return []BuildJob{}
	}
	out := make([]BuildJob, 0, len(rows))
	for _, row := range rows {
		var job BuildJob
		if json.Unmarshal(row.Payload, &job) == nil {
			out = append(out, job)
		}
	}
	return out
}

func (r *RunsRepo) RunningBuildJobs() []BuildJob {
	var rows []buildJobRow
	if err := r.DB.Where("status = ?", BuildJobRunning).Find(&rows).Error; err != nil {
		return []BuildJob{}
	}
	out := make([]BuildJob, 0, len(rows))
	for _, row := range rows {
		var job BuildJob
		if json.Unmarshal(row.Payload, &job) == nil {
			out = append(out, job)
		}
	}
	return out
}

// NodeInvocation stores the completed model call result keyed by the
// deterministic invocation ID so resuming a node reuses the result instead of
// running the model again.
type NodeInvocation struct {
	ID         string             `json:"id"`
	RunID      string             `json:"runId"`
	NodeID     string             `json:"nodeId"`
	Attempt    int                `json:"attempt"`
	Seq        int                `json:"seq"`
	Output     string             `json:"output"`
	SessionID  string             `json:"sessionId,omitempty"`
	GateResult *domain.GateResult `json:"gateResult,omitempty"`
	CreatedAt  *time.Time         `json:"createdAt,omitempty"`
}

type nodeInvocationRow struct {
	ID      string     `gorm:"column:id;primaryKey;size:191"`
	RunID   string     `gorm:"column:run_id;index:idx_node_invocations_run;size:64"`
	NodeID  string     `gorm:"column:node_id;size:64"`
	Payload []byte     `gorm:"column:payload;type:json"`
	Created *time.Time `gorm:"column:created_at"`
	Updated *time.Time `gorm:"column:updated_at"`
}

func (nodeInvocationRow) TableName() string { return "node_invocations" }

func (r *RunsRepo) NodeInvocation(runID, id string) (NodeInvocation, bool) {
	var row nodeInvocationRow
	if err := r.DB.Where("id = ? AND run_id = ?", id, runID).Take(&row).Error; err != nil {
		return NodeInvocation{}, false
	}
	var inv NodeInvocation
	if json.Unmarshal(row.Payload, &inv) != nil {
		return NodeInvocation{}, false
	}
	return inv, true
}

func (r *RunsRepo) SaveNodeInvocation(inv NodeInvocation) error {
	now := time.Now().UTC()
	if inv.CreatedAt == nil {
		inv.CreatedAt = &now
	}
	payload, err := json.Marshal(inv)
	if err != nil {
		return err
	}
	row := nodeInvocationRow{ID: inv.ID, RunID: inv.RunID, NodeID: inv.NodeID, Payload: payload, Created: inv.CreatedAt, Updated: &now}
	result := r.DB.Model(&nodeInvocationRow{}).Where("id = ?", row.ID).Updates(map[string]any{
		"run_id": row.RunID, "node_id": row.NodeID, "payload": row.Payload, "updated_at": now,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return r.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
	}
	return nil
}

// ExecSlot is one held concurrency slot for a long-running AI call or build.
type ExecSlot struct {
	Kind      string     `json:"kind"`
	RunID     string     `json:"runId"`
	NodeID    string     `json:"nodeId"`
	OwnerID   string     `json:"ownerId"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

type execSlotRow struct {
	ID        string     `gorm:"column:id;primaryKey;size:191"`
	Kind      string     `gorm:"column:kind;index:idx_exec_slots_kind;size:32"`
	RunID     string     `gorm:"column:run_id;index:idx_exec_slots_run;size:64"`
	NodeID    string     `gorm:"column:node_id;size:64"`
	OwnerID   string     `gorm:"column:owner_id;size:128"`
	ExpiresAt *time.Time `gorm:"column:expires_at;index:idx_exec_slots_expires;"`
	Created   *time.Time `gorm:"column:created_at"`
	Updated   *time.Time `gorm:"column:updated_at"`
}

func (execSlotRow) TableName() string { return "exec_slots" }

var ErrExecSlotNotFound = errors.New("exec slot not found")

// AcquireExecSlot takes one slot of kind when fewer than limit unexpired slots
// are held. It returns whether the slot was acquired and the active count.
func (r *RunsRepo) AcquireExecSlot(kind string, limit int, id, ownerID, runID, nodeID string, ttl time.Duration) (bool, int, error) {
	if limit <= 0 {
		limit = 1
	}
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	now := time.Now().UTC()
	acquired := false
	active := 0
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAdmissionGate(r.deps, tx, "exec:"+kind); err != nil {
			return err
		}
		if err := tx.Where("kind = ? AND expires_at IS NOT NULL AND expires_at <= ?", kind, now).Delete(&execSlotRow{}).Error; err != nil {
			return err
		}
		// Reuse a stale slot of the same run/node (worker restart or retry)
		// instead of letting it occupy a quota position until TTL expiry.
		var existing execSlotRow
		reused := tx.Where("kind = ? AND run_id = ? AND node_id = ?", kind, runID, nodeID).Take(&existing).Error == nil
		if reused {
			if err := tx.Where("kind = ? AND run_id = ? AND node_id = ?", kind, runID, nodeID).Delete(&execSlotRow{}).Error; err != nil {
				return nil
			}
		}
		var count int64
		if err := tx.Model(&execSlotRow{}).Where("kind = ?", kind).Count(&count).Error; err != nil {
			return err
		}
		if int(count) >= limit {
			if reused {
				// Restore the existing holder row; quota stays full.
				row := execSlotRow{ID: existing.ID, Kind: kind, RunID: runID, NodeID: nodeID, OwnerID: existing.OwnerID, ExpiresAt: existing.ExpiresAt, Created: existing.Created, Updated: &now}
				if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
					return err
				}
			}
			active = int(count)
			return nil
		}
		expires := now.Add(ttl)
		row := execSlotRow{ID: id, Kind: kind, RunID: runID, NodeID: nodeID, OwnerID: ownerID, ExpiresAt: &expires, Created: &now, Updated: &now}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
			return err
		}
		acquired = true
		active = int(count) + 1
		return nil
	}, r.admissionTxOptions()...)
	if err != nil {
		return false, 0, err
	}
	return acquired, active, nil
}

func (r *RunsRepo) ReleaseExecSlot(kind, id string) error {
	return r.DB.Where("kind = ? AND id = ?", kind, id).Delete(&execSlotRow{}).Error
}

func (r *RunsRepo) ExecSlotCount(kind string) int {
	var count int64
	_ = r.DB.Model(&execSlotRow{}).Where("kind = ? AND expires_at IS NOT NULL AND expires_at > ?", kind, time.Now().UTC()).Count(&count).Error
	return int(count)
}
