package store

import (
	"context"
	"fmt"
	"time"
)

type AuditRecord struct {
	ID        int64     `json:"id"`
	JobID     string    `json:"jobId"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	OID       string    `json:"oid"`
	ValueType string    `json:"valueType"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) RecordSetIntent(ctx context.Context, jobID, target, oid, valueType string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit(job_id,action,target,oid,value_type,value_hash,status,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, jobID, "set_requested", target, oid, valueType, "", "pending", time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("记录 SET 审计意图失败: %w", err)
	}
	return nil
}

func (s *Store) RecordSetOutcome(ctx context.Context, jobID, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE audit SET status=? WHERE id=(SELECT id FROM audit WHERE job_id=? AND action='set_requested' ORDER BY id DESC LIMIT 1)`, status, jobID)
	if err != nil {
		return fmt.Errorf("更新 SET 审计结果失败: %w", err)
	}
	return nil
}

func (s *Store) ListAudit(ctx context.Context, jobID string) ([]AuditRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,job_id,action,target,oid,value_type,status,created_at
		FROM audit WHERE job_id=? ORDER BY id`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make([]AuditRecord, 0)
	for rows.Next() {
		var record AuditRecord
		var created string
		if err := rows.Scan(&record.ID, &record.JobID, &record.Action, &record.Target, &record.OID, &record.ValueType, &record.Status, &created); err != nil {
			return nil, err
		}
		if record.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}
