package snmp

import "testing"

func TestNormalizeAndValidateDefaultsAndBounds(t *testing.T) {
	request := Request{
		Targets: []Target{{Host: "192.0.2.10", Version: "v2c", Community: "test-only"}},
		OIDs:    []string{" .1.3.6.1.2.1.1.1.0 "},
	}
	if err := request.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	if request.Operation != "get" || request.Targets[0].Port != 161 || request.Concurrency != 8 || request.TimeoutMS != 2000 {
		t.Fatalf("unexpected defaults: %#v", request)
	}
	if request.OIDs[0] != ".1.3.6.1.2.1.1.1.0" {
		t.Fatalf("OID was not normalized: %q", request.OIDs[0])
	}
}

func TestNormalizeAndValidateAcceptsSNMPv3(t *testing.T) {
	request := Request{
		Targets: []Target{{
			Host:    "router.example.test",
			Version: "v3",
			V3: V3Credentials{
				Username:     "tester",
				Security:     "authPriv",
				AuthProtocol: "SHA256",
				AuthPassword: "auth-password",
				PrivProtocol: "AES",
				PrivPassword: "priv-password",
			},
		}},
		OIDs: []string{"1.3.6.1.2.1.1.3.0"},
	}
	if err := request.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid SNMPv3 request rejected: %v", err)
	}
	if request.Targets[0].Version != "3" {
		t.Fatalf("version was not normalized: %q", request.Targets[0].Version)
	}
}

func TestNormalizeAndValidateExpandsBoundedCIDR(t *testing.T) {
	request := Request{
		Targets: []Target{{Host: "192.0.2.14/30", Version: "2c", Community: "test"}},
		OIDs:    []string{"1.3.6.1.2.1.1.1.0"},
	}
	if err := request.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid CIDR rejected: %v", err)
	}
	if len(request.Targets) != 2 || request.Targets[0].Host != "192.0.2.13" || request.Targets[1].Host != "192.0.2.14" {
		t.Fatalf("unexpected usable hosts: %#v", request.Targets)
	}
}

func TestNormalizeAndValidateAcceptsMoreThanPrevious128TargetLimit(t *testing.T) {
	request := Request{
		Targets: []Target{{Host: "192.0.2.0/24", Version: "2c", Community: "test"}},
		OIDs:    []string{"1.3.6.1.2.1.1.1.0"},
	}
	if err := request.NormalizeAndValidate(); err != nil {
		t.Fatalf("/24 CIDR should expand beyond the former 128 target limit: %v", err)
	}
	if len(request.Targets) != 254 {
		t.Fatalf("got %d usable addresses, want 254", len(request.Targets))
	}
}

func TestNormalizeAndValidateSETRequiresExplicitConfirmation(t *testing.T) {
	request := Request{
		Targets:    []Target{{Host: "192.0.2.10", Version: "2c", Community: "test"}},
		OIDs:       []string{"1.3.6.1.2.1.1.5.0"},
		Operation:  "set",
		SetEnabled: true,
		SetType:    "OctetString",
		SetValue:   "edge-router",
	}
	if err := request.NormalizeAndValidate(); err == nil {
		t.Fatal("SET must reject requests without explicit confirmation")
	}
	request.SetConfirmed = true
	if err := request.NormalizeAndValidate(); err != nil {
		t.Fatalf("confirmed SET request rejected: %v", err)
	}
	if request.Retries != 0 {
		t.Fatalf("SET retries must be disabled, got %d", request.Retries)
	}
}

func TestValidateSetValueRejectsUnsupportedAndInvalidTypes(t *testing.T) {
	for _, test := range []struct{ kind, value string }{
		{kind: "Integer", value: "2147483648"},
		{kind: "Counter64", value: "-1"},
		{kind: "IPAddress", value: "2001:db8::1"},
		{kind: "Opaque", value: "abc"},
	} {
		if err := validateSetValue(test.kind, test.value); err == nil {
			t.Errorf("expected %s value %q to be rejected", test.kind, test.value)
		}
	}
}

func TestExpandCIDRTargetsSupportsIPv6AndSmallIPv4Prefixes(t *testing.T) {
	tests := []struct {
		name string
		cidr string
		want []string
	}{
		{name: "IPv4 /31 includes both endpoints", cidr: "192.0.2.10/31", want: []string{"192.0.2.10", "192.0.2.11"}},
		{name: "IPv4 /32 single target", cidr: "192.0.2.10/32", want: []string{"192.0.2.10"}},
		{name: "IPv6 bounded range", cidr: "2001:db8::/126", want: []string{"2001:db8::", "2001:db8::1", "2001:db8::2", "2001:db8::3"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ExpandCIDRTargets([]Target{{Host: test.cidr}})
			if err != nil {
				t.Fatalf("expand CIDR: %v", err)
			}
			if len(got) != len(test.want) {
				t.Fatalf("got %d targets, want %d", len(got), len(test.want))
			}
			for i := range test.want {
				if got[i].Host != test.want[i] {
					t.Fatalf("target %d: got %q, want %q", i, got[i].Host, test.want[i])
				}
			}
		})
	}
}

func TestNormalizeAndValidateRejectsUnsafeOrInvalidInputs(t *testing.T) {
	oversizedWalk := Request{OIDs: []string{"1.3.6.1"}, Operation: "walk", WalkLimit: MaxWalkResults}
	for range 41 {
		oversizedWalk.Targets = append(oversizedWalk.Targets, Target{Host: "192.0.2.10", Version: "2c", Community: "x"})
	}
	tests := []struct {
		name    string
		request Request
	}{
		{
			name: "CIDR is not an explicit target",
			request: Request{Targets: []Target{{Host: "192.0.0.0/16", Version: "2c", Community: "x"}}, OIDs: []string{"1.3.6.1"}},
		},
		{
			name: "malformed OID",
			request: Request{Targets: []Target{{Host: "192.0.2.10", Version: "2c", Community: "x"}}, OIDs: []string{"sysDescr"}},
		},
		{
			name: "concurrency above hard cap",
			request: Request{Targets: []Target{{Host: "192.0.2.10", Version: "2c", Community: "x"}}, OIDs: []string{"1.3.6.1"}, Concurrency: MaxConcurrency + 1},
		},
		{
			name: "SNMPv3 weak passphrase",
			request: Request{Targets: []Target{{Host: "192.0.2.10", Version: "3", V3: V3Credentials{Username: "tester", Security: "authPriv", AuthProtocol: "SHA", AuthPassword: "short", PrivProtocol: "AES", PrivPassword: "short"}}}, OIDs: []string{"1.3.6.1"}},
		},
		{
			name: "walk result budget exceeded",
			request: oversizedWalk,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.request.NormalizeAndValidate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
