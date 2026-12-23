package store

import (
	"context"
	"testing"
	"time"

	"snmpdesk/internal/snmp"
)

func TestStorePersistsJobSummaryAndResults(t *testing.T) {
	history, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer history.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	job := JobRecord{ID: "job-1", Status: "running", Total: 1, CreatedAt: now, UpdatedAt: now}
	if err := history.SaveSummary(context.Background(), job); err != nil {
		t.Fatalf("save job: %v", err)
	}
	if err := history.RecordSetIntent(context.Background(), job.ID, "192.0.2.1:161", ".1.3.6.1", "OctetString"); err != nil {
		t.Fatalf("save SET audit intent: %v", err)
	}
	if err := history.RecordSetOutcome(context.Background(), job.ID, "success"); err != nil {
		t.Fatalf("save SET audit outcome: %v", err)
	}
	audit, err := history.ListAudit(context.Background(), job.ID)
	if err != nil || len(audit) != 1 {
		t.Fatalf("list SET audit: %d, %v", len(audit), err)
	}
	if audit[0].Status != "success" {
		t.Fatalf("unexpected audit record: %#v", audit[0])
	}
	result := snmp.Result{Target: "192.0.2.1:161", OID: ".1.3.6.1", Status: "success", Value: "router"}
	if err := history.AppendResults(context.Background(), job.ID, []snmp.Result{result}, 0); err != nil {
		t.Fatalf("save result: %v", err)
	}
	job.Status = "completed"
	job.Completed = 1
	job.Success = 1
	job.UpdatedAt = now.Add(time.Second)
	if err := history.SaveSummary(context.Background(), job); err != nil {
		t.Fatalf("update summary: %v", err)
	}

	loaded, found, err := history.GetJob(context.Background(), job.ID)
	if err != nil || !found {
		t.Fatalf("get job: found=%v err=%v", found, err)
	}
	if loaded.Status != "completed" || len(loaded.Results) != 1 || loaded.Results[0].Value != "router" {
		t.Fatalf("unexpected loaded record: %#v", loaded)
	}
	items, err := history.ListJobs(context.Background(), 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("list jobs: %d, %v", len(items), err)
	}
	if err := history.DeleteJob(context.Background(), job.ID); err != nil {
		t.Fatalf("delete job: %v", err)
	}
	if _, found, err := history.GetJob(context.Background(), job.ID); err != nil || found {
		t.Fatalf("deleted job still exists: found=%v err=%v", found, err)
	}
}
