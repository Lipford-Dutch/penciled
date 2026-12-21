package netguard

import (
	"errors"
	"net/netip"
	"testing"
)

func TestAllowed(t *testing.T) {
	cases := []struct {
		ip        string
		want      bool
		wantLocal bool
	}{
		// Public unicast.
		{"93.184.216.34", true, true},
		{"2606:2800:220:1:248:1893:25c8:1946", true, true},

		// Loopback and private: allowed only when allowLocal is true.
		{"127.0.0.1", false, true},
		{"::1", false, true},
		{"::ffff:127.0.0.1", false, true},
		{"10.0.0.1", false, true},
		{"172.16.0.1", false, true},
		{"192.168.1.1", false, true},
		{"::ffff:192.168.1.1", false, true},
		{"fd12:3456:789a::1", false, true},

		// Link-local and cloud metadata: always blocked.
		{"169.254.169.254", false, false},
		{"::ffff:169.254.169.254", false, false},
		{"fe80::1", false, false},
		{"fe80::1%eth0", false, false},
		{"fd00:ec2::254", false, false},
		{"168.63.129.16", false, false},

		// CGNAT, 0.0.0.0/8, benchmark, reserved, NAT64, 6to4, multicast, unspecified: always blocked.
		{"100.64.0.1", false, false},
		{"100.100.100.200", false, false},
		{"0.0.0.0", false, false},
		{"0.1.2.3", false, false},
		{"198.18.0.1", false, false},
		{"198.19.255.254", false, false},
		{"240.0.0.1", false, false},
		{"64:ff9b::127.0.0.1", false, false},
		{"64:ff9b:1::10.0.0.1", false, false},
		{"2002:7f00:0001::1", false, false},
		{"::127.0.0.1", false, false},
		{"224.0.0.1", false, false},
		{"ff02::1", false, false},
		{"::", false, false},
	}

	for _, tc := range cases {
		ip := netip.MustParseAddr(tc.ip)
		if got := Allowed(ip, false); got != tc.want {
			t.Errorf("Allowed(%s, false) = %v, want %v", tc.ip, got, tc.want)
		}
		if got := Allowed(ip, true); got != tc.wantLocal {
			t.Errorf("Allowed(%s, true) = %v, want %v", tc.ip, got, tc.wantLocal)
		}
	}

	if Allowed(netip.Addr{}, true) {
		t.Error("zero Addr was allowed")
	}
}

func TestControl(t *testing.T) {
	sentinel := errors.New("blocked")
	ctrl := Control(true, sentinel)

	if err := ctrl("tcp", "127.0.0.1:443", nil); err != nil {
		t.Errorf("loopback in local mode: %v", err)
	}
	for _, addr := range []string{"169.254.169.254:80", "100.64.0.1:443", "[fd00:ec2::254]:80", "not-an-addr"} {
		if err := ctrl("tcp", addr, nil); !errors.Is(err, sentinel) {
			t.Errorf("Control(%q) = %v, want sentinel", addr, err)
		}
	}
}
