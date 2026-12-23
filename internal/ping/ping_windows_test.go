//go:build windows

package ping

import (
	"context"
	"testing"
	"time"
)

func TestProbeIPv6LoopbackWhenAvailable(t *testing.T) {
	result := Probe(context.Background(), "::1", 2*time.Second)
	if !result.Reachable && result.Error != "" {
		t.Skipf("IPv6 loopback is unavailable on this machine: %s", result.Error)
	}
	if !result.Reachable {
		t.Fatal("expected IPv6 loopback to be reachable")
	}
}
