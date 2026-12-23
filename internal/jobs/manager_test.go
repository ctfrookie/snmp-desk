package jobs

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"snmpdesk/internal/snmp"
)

type executorFunc func(context.Context, snmp.Target, snmp.Request) []snmp.Result

func (fn executorFunc) Execute(ctx context.Context, target snmp.Target, request snmp.Request) []snmp.Result {
	return fn(ctx, target, request)
}

func validRequest() snmp.Request {
	return snmp.Request{
		Targets: []snmp.Target{
			{Host: "192.0.2.10", Version: "2c", Community: "test"},
			{Host: "192.0.2.11", Version: "2c", Community: "test"},
		},
		OIDs: []string{"1.3.6.1.2.1.1.1.0"},
	}
}

func TestManagerExecutesExplicitTargetsAndCollectsResults(t *testing.T) {
	manager := NewManager(executorFunc(func(_ context.Context, target snmp.Target, request snmp.Request) []snmp.Result {
		return []snmp.Result{{Target: target.Host, OID: request.OIDs[0], Status: "success"}}
	}))
	defer manager.Close()

	started, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("start job: %v", err)
	}
	completed := waitForStatus(t, manager, started.ID, "completed")
	if completed.Completed != 2 || completed.Success != 2 || len(completed.Results) != 2 {
		t.Fatalf("unexpected result snapshot: %#v", completed)
	}
}

func TestManagerCancelsRunningJob(t *testing.T) {
	manager := NewManager(executorFunc(func(ctx context.Context, _ snmp.Target, _ snmp.Request) []snmp.Result {
		<-ctx.Done()
		return nil
	}))
	defer manager.Close()

	started, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("start job: %v", err)
	}
	if !manager.Cancel(started.ID) {
		t.Fatal("expected cancellation request to succeed")
	}
	waitForStatus(t, manager, started.ID, "cancelled")
}

func TestManagerRequiresServerSideSETOptIn(t *testing.T) {
	var calls atomic.Int32
	manager := NewManager(executorFunc(func(context.Context, snmp.Target, snmp.Request) []snmp.Result {
		calls.Add(1)
		return []snmp.Result{{Status: "success"}}
	}))
	request := snmp.Request{
		Targets:      []snmp.Target{{Host: "192.0.2.10", Version: "2c", Community: "test"}},
		OIDs:         []string{"1.3.6.1.2.1.1.5.0"},
		Operation:    "set",
		SetEnabled:   true,
		SetConfirmed: true,
		SetType:      "OctetString",
		SetValue:     "device",
	}
	if _, err := manager.Start(request); err == nil {
		t.Fatal("SET must require the server-side opt-in")
	}
	if calls.Load() != 0 {
		t.Fatal("SET executor ran while server-side opt-in was disabled")
	}
	manager.EnableSet(true)
	started, err := manager.Start(request)
	if err != nil {
		t.Fatalf("SET should be accepted after server opt-in: %v", err)
	}
	defer manager.Close()
	waitForStatus(t, manager, started.ID, "completed")
}

func waitForStatus(t *testing.T, manager *Manager, id, status string) *Job {
	t.Helper()
	deadline := time.After(2 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline:
			job, _ := manager.Get(id)
			t.Fatalf("job did not reach %q; current job: %#v", status, job)
		case <-ticker.C:
			job, ok := manager.Get(id)
			if ok && job.Status == status {
				return job
			}
		}
	}
}
