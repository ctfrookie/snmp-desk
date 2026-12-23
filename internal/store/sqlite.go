package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"snmpdesk/internal/snmp"
)

type JobRecord struct {
	ID        string        `json:"id"`
	Status    string        `json:"status"`
	Total     int           `json:"total"`
	Completed int           `json:"completed"`
	Success   int           `json:"success"`
	Failed    int           `json:"failed"`
	Truncated bool          `json:"truncated"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
	Results   []snmp.Result `json:"results,omitempty"`
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("SQLite 历史数据库路径不能为空")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, fmt.Errorf("创建历史数据目录失败: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 历史数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, statement := range []string{
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		`CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			status TEXT NOT NULL,
			total INTEGER NOT NULL,
			completed INTEGER NOT NULL,
			success INTEGER NOT NULL,
			failed INTEGER NOT NULL,
			truncated INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS results (
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			ordinal INTEGER NOT NULL,
			data TEXT NOT NULL,
			PRIMARY KEY(job_id, ordinal)
		)`,
		"CREATE INDEX IF NOT EXISTS results_job_idx ON results(job_id, ordinal)",
		`CREATE TABLE IF NOT EXISTS audit (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			action TEXT NOT NULL,
			target TEXT NOT NULL,
			oid TEXT NOT NULL,
			value_type TEXT NOT NULL,
			value_hash TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			return nil, fmt.Errorf("初始化 SQLite 历史数据库失败: %w", err)
		}
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) SaveSummary(ctx context.Context, job JobRecord) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO jobs(id,status,total,completed,success,failed,truncated,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET status=excluded.status,total=excluded.total,completed=excluded.completed,
		success=excluded.success,failed=excluded.failed,truncated=excluded.truncated,updated_at=excluded.updated_at`,
		job.ID, job.Status, job.Total, job.Completed, job.Success, job.Failed, job.Truncated,
		job.CreatedAt.UTC().Format(time.RFC3339Nano), job.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("保存任务历史失败: %w", err)
	}
	return nil
}

func (s *Store) AppendResults(ctx context.Context, jobID string, results []snmp.Result, offset int) error {
	if len(results) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启结果历史事务失败: %w", err)
	}
	defer tx.Rollback()
	statement, err := tx.PrepareContext(ctx, "INSERT INTO results(job_id,ordinal,data) VALUES(?,?,?)")
	if err != nil {
		return fmt.Errorf("准备结果历史语句失败: %w", err)
	}
	defer statement.Close()
	for index, result := range results {
		encoded, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("编码结果历史失败: %w", err)
		}
		if _, err := statement.ExecContext(ctx, jobID, offset+index, string(encoded)); err != nil {
			return fmt.Errorf("写入结果历史失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交结果历史失败: %w", err)
	}
	return nil
}

func (s *Store) GetJob(ctx context.Context, id string) (JobRecord, bool, error) {
	job, err := scanJob(s.db.QueryRowContext(ctx, `SELECT id,status,total,completed,success,failed,truncated,created_at,updated_at FROM jobs WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return JobRecord{}, false, nil
	}
	if err != nil {
		return JobRecord{}, false, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT data FROM results WHERE job_id=? ORDER BY ordinal", id)
	if err != nil {
		return JobRecord{}, false, err
	}
	defer rows.Close()
	job.Results = make([]snmp.Result, 0)
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil {
			return JobRecord{}, false, err
		}
		var result snmp.Result
		if err := json.Unmarshal([]byte(encoded), &result); err != nil {
			return JobRecord{}, false, fmt.Errorf("解析任务结果历史失败: %w", err)
		}
		job.Results = append(job.Results, result)
	}
	return job, true, rows.Err()
}

func (s *Store) ListJobs(ctx context.Context, limit int) ([]JobRecord, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,status,total,completed,success,failed,truncated,created_at,updated_at
		FROM jobs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]JobRecord, 0)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *Store) DeleteJob(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM jobs WHERE id=?", id)
	return err
}

func (s *Store) PruneBefore(ctx context.Context, cutoff time.Time) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM jobs WHERE created_at < ?", cutoff.UTC().Format(time.RFC3339Nano))
	return err
}

func (s *Store) MarkInterrupted(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "UPDATE jobs SET status='failed', updated_at=? WHERE status IN ('queued','running')", time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (JobRecord, error) {
	var job JobRecord
	var created, updated string
	var truncated int
	if err := row.Scan(&job.ID, &job.Status, &job.Total, &job.Completed, &job.Success, &job.Failed, &truncated, &created, &updated); err != nil {
		return JobRecord{}, err
	}
	job.Truncated = truncated != 0
	var err error
	if job.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return JobRecord{}, err
	}
	if job.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
		return JobRecord{}, err
	}
	return job, nil
}
