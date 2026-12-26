//go:build !windows

package main

import (
	"net"
	"net/netip"
)

func mobileLANAddress() string {
	adapters, _ := net.Interfaces()
	var candidates []mobileLANIPv4
	for _, adapter := range adapters {
		if adapter.Flags&net.FlagUp == 0 || adapter.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 ||
			!isMobileLANAdapter(adapter.Name) {
			continue
		}
		addresses, _ := adapter.Addrs()
		for _, address := range addresses {
			if prefix, err := netip.ParsePrefix(address.String()); err == nil {
				candidates = append(candidates, mobileLANIPv4{prefix: prefix})
			}
		}
	}
	return selectMobileLANAddress(candidates)
}
