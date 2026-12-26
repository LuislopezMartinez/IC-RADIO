package main

import (
	"net/netip"
	"strings"
)

type mobileLANIPv4 struct {
	prefix  netip.Prefix
	gateway bool
	metric  uint32
}

func selectMobileLANAddress(addresses []mobileLANIPv4) string {
	var best mobileLANIPv4
	for _, address := range addresses {
		ip := address.prefix.Addr()
		if !address.prefix.IsValid() || !ip.Is4() || !ip.IsPrivate() || address.prefix.Bits() >= 32 {
			continue
		}
		if !best.prefix.IsValid() || address.gateway && !best.gateway ||
			address.gateway == best.gateway && address.metric < best.metric {
			best = address
		}
	}
	if !best.prefix.IsValid() {
		return ""
	}
	return best.prefix.Addr().String()
}

func isMobileLANAdapter(name string) bool {
	name = strings.ToLower(name)
	for _, excluded := range [...]string{
		"tailscale", "wireguard", "wintun", "openvpn", "tap-windows", "vpn",
		"vmware", "virtualbox", "host-only", "vethernet",
	} {
		if strings.Contains(name, excluded) {
			return false
		}
	}
	return true
}
