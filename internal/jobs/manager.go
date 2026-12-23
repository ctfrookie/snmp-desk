package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"snmpdesk/internal/snmp"
	"snmpdesk/internal/store"
	"snmpdesk/internal/traps"
)

const jobRetention = 12 * time.Hour
const maxActiveJobs = 4

type Job struct {
	ID        string        `json:"id"`
	Status    string        `json:"status"`
	Total     int           `json:"total"`
	Completed int           `json:"completed"`
	Success   int           `json:"success"`
	Failed    int           `json:"failed"`
	Truncated bool          `json:"truncated"`
	Error     string        `json:"error,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
	Results   []snmp.Result `json:"results"`
	mu        sync.RWMutex
	cancel    context.CancelFunc
}

type Manager struct {
	mu       sync.RWMutex
	jobs     map[string]*Job
	executor snmp.Executor
	allowSet bool
	history  *store.Store
	wg       sync.WaitGroup
	trap     *traps.Manager
}

func NewManager(executor snmp.Executor) *Manager {
	return &Manager{jobs: make(map[string]*Job), executor: executor, trap: traps.NewManager()}
}

func (m *Manager) Traps() *traps.Manager { return m.trap }

func (m *Manager) EnableSet(enabled bool) {
	m.mu.Lock()
	m.allowSet = enabled
	m.mu.Unlock()
}

func (m *Manager) SetAllowed() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.allowSet
}

func (m *Manager) SetHistory(history *store.Store) {
	m.mu.Lock()
	m.history = history
	m.mu.Unlock()
}

func (m *Manager) Start(request snmp.Request) (*Job, error) {
	m.mu.RLock()
	allowSet := m.allowSet
	m.mu.RUnlock()
	if request.Operation == "set" && !allowSet {
		return nil, fmt.Errorf("SET 功能默认关闭；请在服务端显式设置 SNMPTEST_ALLOW_SET=true 后再使用")
	}
	if err := request.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now().UTC()
	job := &Job{
		ID:        id,
		Status:    "queued",
		Total:     len(request.Targets),
		CreatedAt: now,
		UpdatedAt: now,
		Results:   make([]snmp.Result, 0),
		cancel:    cancel,
	}
	m.mu.RLock()
	history := m.history
	m.mu.RUnlock()
	m.mu.Lock()
	m.pruneLocked(now)
	active := 0
	for _, existing := range m.jobs {
		existing.mu.RLock()
		if existing.Status == "queued" || existing.Status == "running" {
			active++
		}
		existing.mu.RUnlock()
	}
	if active >= maxActiveJobs {
		m.mu.Unlock()
		cancel()
		return nil, fmt.Errorf("同时运行的任务数量已达到上限 (%d)", maxActiveJobs)
	}
	if history != nil {
		if err := history.SaveSummary(context.Background(), jobRecord(job)); err != nil {
			m.mu.Unlock()
			cancel()
			return nil, err
		}
		if request.Operation == "set" {
			target := request.Targets[0]
			if err := history.RecordSetIntent(context.Background(), job.ID, fmt.Sprintf("%s:%d", target.Host, target.Port), request.OIDs[0], request.SetType); err != nil {
				_ = history.DeleteJob(context.Background(), job.ID)
				m.mu.Unlock()
				cancel()
				return nil, err
			}
		}
	}
	m.jobs[id] = job
	m.wg.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()
		m.run(ctx, job, request)
	}()
	return job.snapshot(), nil
}

func (m *Manager) Get(id string) (*Job, bool) {
	m.mu.RLock()
	job, ok := m.jobs[id]
	m.mu.RUnlock()
	if !ok {
		m.mu.RLock()
		history := m.history
		m.mu.RUnlock()
		if history != nil {
			record, found, err := history.GetJob(context.Background(), id)
			if err == nil && found {
				return recordJob(record), true
			}
		}
		return nil, false
	}
	return job.snapshot(), true
}

func (m *Manager) Cancel(id string) bool {
	m.mu.RLock()
	job, ok := m.jobs[id]
	m.mu.RUnlock()
	if !ok {
		return false
	}
	job.mu.Lock()
	if job.Status == "completed" || job.Status == "cancelled" || job.Status == "failed" {
		job.mu.Unlock()
		return false
	}
	job.cancel()
	job.UpdatedAt = time.Now().UTC()
	job.mu.Unlock()
	m.persistSummary(job)
	return true
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	job, ok := m.jobs[id]
	if !ok {
		history := m.history
		m.mu.Unlock()
		if history == nil {
			return fmt.Errorf("历史任务不存在")
		}
		return history.DeleteJob(context.Background(), id)
	}
	job.mu.Lock()
	if job.Status == "queued" || job.Status == "running" {
		job.mu.Unlock()
		m.mu.Unlock()
		return fmt.Errorf("运行中的任务不能删除，请先取消任务")
	}
	if m.history != nil {
		if err := m.history.DeleteJob(context.Background(), id); err != nil {
			job.mu.Unlock()
			m.mu.Unlock()
			return err
		}
	}
	delete(m.jobs, id)
	job.mu.Unlock()
	m.mu.Unlock()
	return nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	for _, job := range m.jobs {
		job.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
	m.trap.Stop()
}

func (m *Manager) run(ctx context.Context, job *Job, request snmp.Request) {
	defer job.cancel()
	job.mu.Lock()
	job.Status = "running"
	job.UpdatedAt = time.Now().UTC()
	job.mu.Unlock()
	m.persistSummary(job)

	workers := min(request.Concurrency, len(request.Targets))
	targets := make(chan snmp.Target)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for target := range targets {
				if ctx.Err() != nil {
					return
				}
				results := m.executor.Execute(ctx, target, request)
				if request.Operation == "set" {
					status := "error"
					if len(results) > 0 && results[0].Status == "success" {
						status = "success"
					}
					if err := m.recordSetOutcome(job.ID, status); err != nil {
						results = append(results, snmp.Result{Target: fmt.Sprintf("%s:%d", target.Host, target.Port), Operation: "set_audit", OID: request.OIDs[0], Status: "error", Error: "SET 审计状态写入失败: " + err.Error(), Time: time.Now().UTC().Format(time.RFC3339Nano)})
						job.mu.Lock()
						job.Status = "failed"
						job.Error = "SET 已执行，但审计状态写入失败；请核查设备状态"
						job.cancel()
						job.mu.Unlock()
					}
				}
				m.addResults(job, results)
				job.mu.Lock()
				if job.Status != "failed" {
					job.Completed++
				}
				job.UpdatedAt = time.Now().UTC()
				job.mu.Unlock()
				m.persistSummary(job)
			}
		}()
	}

	feedDone := make(chan struct{})
	go func() {
		defer close(feedDone)
		defer close(targets)
		for _, target := range request.Targets {
			select {
			case targets <- target:
			case <-ctx.Done():
				return
			}
		}
	}()
	<-feedDone
	wg.Wait()

	job.mu.Lock()
	if job.Status == "failed" {
		job.Status = "failed"
	} else if job.Truncated {
		job.Status = "completed"
	} else if ctx.Err() != nil {
		job.Status = "cancelled"
	} else {
		job.Status = "completed"
	}
	job.UpdatedAt = time.Now().UTC()
	job.mu.Unlock()
	m.persistSummary(job)
}

func (m *Manager) addResults(job *Job, results []snmp.Result) {
	m.mu.RLock()
	history := m.history
	m.mu.RUnlock()
	job.mu.Lock()
	defer job.mu.Unlock()
	remaining := snmp.MaxResultsPerJob - len(job.Results)
	if remaining <= 0 {
		job.Truncated = true
		job.cancel()
		return
	}
	if len(results) > remaining {
		results = results[:remaining]
		job.Truncated = true
		job.cancel()
	}
	if history != nil {
		if err := history.AppendResults(context.Background(), job.ID, results, len(job.Results)); err != nil {
			job.Status = "failed"
			job.Error = "结果历史写入失败，已停止任务: " + err.Error()
			job.cancel()
			return
		}
	}
	job.Results = append(job.Results, results...)
	for _, result := range results {
		if result.Status == "success" {
			job.Success++
		} else {
			job.Failed++
		}
	}
	job.UpdatedAt = time.Now().UTC()
}

func (job *Job) snapshot() *Job {
	job.mu.RLock()
	defer job.mu.RUnlock()
	copy := &Job{
		ID:        job.ID,
		Status:    job.Status,
		Total:     job.Total,
		Completed: job.Completed,
		Success:   job.Success,
		Failed:    job.Failed,
		Truncated: job.Truncated,
		Error:     job.Error,
		CreatedAt: job.CreatedAt,
		UpdatedAt: job.UpdatedAt,
		Results:   append([]snmp.Result(nil), job.Results...),
	}
	return copy
}

func (m *Manager) persistSummary(job *Job) {
	m.mu.RLock()
	history := m.history
	m.mu.RUnlock()
	if history == nil {
		return
	}
	if err := history.SaveSummary(context.Background(), jobRecord(job.snapshot())); err != nil {
		job.mu.Lock()
		job.Status = "failed"
		job.Error = "任务历史写入失败，已停止任务: " + err.Error()
		job.cancel()
		job.mu.Unlock()
	}
}

func (m *Manager) recordSetOutcome(jobID, status string) error {
	m.mu.RLock()
	history := m.history
	m.mu.RUnlock()
	if history != nil {
		return history.RecordSetOutcome(context.Background(), jobID, status)
	}
	return nil
}

func jobRecord(job *Job) store.JobRecord {
	return store.JobRecord{ID: job.ID, Status: job.Status, Total: job.Total, Completed: job.Completed, Success: job.Success, Failed: job.Failed, Truncated: job.Truncated, CreatedAt: job.CreatedAt, UpdatedAt: job.UpdatedAt, Results: append([]snmp.Result(nil), job.Results...)}
}

func recordJob(record store.JobRecord) *Job {
	return &Job{ID: record.ID, Status: record.Status, Total: record.Total, Completed: record.Completed, Success: record.Success, Failed: record.Failed, Truncated: record.Truncated, Error: "", CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt, Results: append([]snmp.Result(nil), record.Results...)}
}

func (m *Manager) pruneLocked(now time.Time) {
	for id, job := range m.jobs {
		job.mu.RLock()
		expired := now.Sub(job.CreatedAt) > jobRetention && (job.Status == "completed" || job.Status == "cancelled" || job.Status == "failed")
		job.mu.RUnlock()
		if expired {
			delete(m.jobs, id)
		}
	}
}

func newID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("生成任务 ID 失败: %w", err)
	}
	return hex.EncodeToString(bytes[:]), nil
}
