package ping

import (
	"context"
	"testing"
	"time"
)

func TestNormalizeHostsExpandsCIDRAndDeduplicates(t *testing.T) {
	hosts, err := NormalizeHosts([]string{"192.0.2.0/30", "192.0.2.1", "example.com"})
	if err != nil {
		t.Fatalf("NormalizeHosts returned error: %v", err)
	}
	if len(hosts) != 3 {
		t.Fatalf("expected 3 hosts, got %v", hosts)
	}
	if hosts[0] != "192.0.2.1" || hosts[1] != "192.0.2.2" || hosts[2] != "example.com" {
		t.Fatalf("unexpected hosts: %v", hosts)
	}
}

func TestNormalizeHostsRejectsInvalidInput(t *testing.T) {
	if _, err := NormalizeHosts(nil); err == nil {
		t.Fatal("expected error for empty host list")
	}
	if _, err := NormalizeHosts([]string{"http://example.com"}); err == nil {
		t.Fatal("expected error for URL-like host")
	}
}

func TestProbeLoopback(t *testing.T) {
	result := Probe(context.Background(), "127.0.0.1", 2*time.Second)
	if !result.Reachable {
		t.Fatalf("expected loopback to be reachable, got error: %s", result.Error)
	}
	report := BuildReport([]Result{result}, time.Second)
	if report.Total != 1 || report.Reachable != 1 || report.Unreachable != 0 {
		t.Fatalf("unexpected report: %+v", report)
	}
}
