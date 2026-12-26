package main

import (
	"net/netip"
	"testing"
)

func TestMobileLANAddressPrefersLocalGateway(t *testing.T) {
	addresses := []mobileLANIPv4{
		{prefix: netip.MustParsePrefix("100.64.10.5/32"), gateway: true},
		{prefix: netip.MustParsePrefix("10.13.0.4/32"), gateway: true},
		{prefix: netip.MustParsePrefix("172.22.0.1/24"), metric: 10},
		{prefix: netip.MustParsePrefix("192.168.10.22/24"), gateway: true, metric: 30},
		{prefix: netip.MustParsePrefix("192.168.10.23/24"), gateway: true, metric: 20},
	}
	if got := selectMobileLANAddress(addresses); got != "192.168.10.23" {
		t.Fatalf("LAN address = %q", got)
	}
	if got := selectMobileLANAddress(addresses[:2]); got != "" {
		t.Fatalf("a non-LAN address was selected for the QR: %q", got)
	}
}

func TestMobileLANAdapterRejectsTunnelAndVirtualRoutes(t *testing.T) {
	for _, name := range []string{"Tailscale Tunnel", "WireGuard", "vEthernet (Default Switch)", "VirtualBox Host-Only"} {
		if isMobileLANAdapter(name) {
			t.Errorf("%s was accepted for local pairing", name)
		}
	}
	if !isMobileLANAdapter("Ethernet Intel Gigabit") || !isMobileLANAdapter("Wi-Fi") {
		t.Fatal("an Ethernet or Wi-Fi LAN was excluded")
	}
}
