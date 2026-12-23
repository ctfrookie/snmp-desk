package traps

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"
)

func TestValidateBindRequiresExplicitHighPortIP(t *testing.T) {
	for _, bind := range []string{"", "0.0.0.0:162", "localhost:1162", "192.0.2.1:abc", "192.0.2.1:1162"} {
		err := validateBind(bind)
		if bind == "192.0.2.1:1162" && err != nil {
			t.Errorf("expected valid bind address, got %v", err)
		}
		if bind != "192.0.2.1:1162" && err == nil {
			t.Errorf("expected %q to be rejected", bind)
		}
	}
}

func TestTrapListenerReceivesOnlyMatchingCommunity(t *testing.T) {
	probe, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("allocate test UDP port: %v", err)
	}
	port := probe.LocalAddr().(*net.UDPAddr).Port
	probe.Close()
	bind := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	manager := NewManager()
	if err := manager.Start(bind, "expected-community"); err != nil {
		t.Fatalf("start trap listener: %v", err)
	}
	defer manager.Stop()

	for _, community := range []string{"wrong-community", "expected-community"} {
		packet := &gosnmp.GoSNMP{Version: gosnmp.Version2c, Community: community}
		encoded, err := packet.SnmpEncodePacket(gosnmp.SNMPv2Trap, []gosnmp.SnmpPDU{{Name: ".1.3.6.1.2.1.1.1.0", Type: gosnmp.OctetString, Value: []byte("test trap")}}, 0, 0)
		if err != nil {
			t.Fatalf("encode trap: %v", err)
		}
		connection, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port})
		if err != nil {
			t.Fatalf("dial trap listener: %v", err)
		}
		_, writeErr := connection.Write(encoded)
		connection.Close()
		if writeErr != nil {
			t.Fatalf("send test trap: %v", writeErr)
		}
		deadline, cancel := context.WithTimeout(context.Background(), time.Second)
		for len(manager.Events(1)) == 0 && community == "expected-community" {
			select {
			case <-deadline.Done():
				cancel()
				t.Fatal("matching community trap was not received")
			case <-time.After(5 * time.Millisecond):
			}
		}
		cancel()
		if community == "wrong-community" && len(manager.Events(1)) != 0 {
			t.Fatal("trap with mismatched community was accepted")
		}
	}
	if got := len(manager.Events(1)); got != 1 {
		t.Fatalf("got %d matching traps, want 1", got)
	}
}

func TestEventQueueIsBoundedAndDoesNotStoreCommunity(t *testing.T) {
	manager := NewManager()
	packet := &gosnmp.SnmpPacket{
		Version:   gosnmp.Version2c,
		PDUType:   gosnmp.SNMPv2Trap,
		Community: "private-community",
		Variables: []gosnmp.SnmpPDU{{Name: ".1.3.6.1", Type: gosnmp.OctetString, Value: []byte("link up")}},
	}
	source := &net.UDPAddr{IP: net.ParseIP("192.0.2.1"), Port: 40000}
	for range MaxEvents + 1 {
		manager.appendEvent(packet, source)
	}
	status := manager.Status()
	if status.Count != MaxEvents+1 || status.Dropped != 1 {
		t.Fatalf("unexpected queue status: %#v", status)
	}
	events := manager.Events(1)
	if len(events) != 1 || events[0].Community != "已验证（不记录）" {
		t.Fatalf("unexpected event: %#v", events)
	}
	if strings.Contains(events[0].Community, "private-community") {
		t.Fatal("community value must not be stored in event")
	}
}
