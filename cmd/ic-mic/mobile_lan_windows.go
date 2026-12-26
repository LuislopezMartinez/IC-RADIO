package main

import (
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

func mobileLANAddress() string {
	const includeGateways = 0x0080
	var size uint32 = 15000
	var candidates []mobileLANIPv4
	for range 3 {
		data := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&data[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, includeGateways, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return ""
		}
		for adapter := first; adapter != nil; adapter = adapter.Next {
			if adapter.OperStatus != windows.IfOperStatusUp ||
				(adapter.IfType != windows.IF_TYPE_ETHERNET_CSMACD && adapter.IfType != windows.IF_TYPE_IEEE80211) ||
				!isMobileLANAdapter(windows.UTF16PtrToString(adapter.FriendlyName)+" "+windows.UTF16PtrToString(adapter.Description)) {
				continue
			}
			for unicast := adapter.FirstUnicastAddress; unicast != nil; unicast = unicast.Next {
				ip, ok := netip.AddrFromSlice(unicast.Address.IP())
				if !ok {
					continue
				}
				prefix := netip.PrefixFrom(ip.Unmap(), int(unicast.OnLinkPrefixLength))
				candidate := mobileLANIPv4{prefix: prefix, metric: adapter.Ipv4Metric}
				for gateway := adapter.FirstGatewayAddress; gateway != nil; gateway = gateway.Next {
					if address, ok := netip.AddrFromSlice(gateway.Address.IP()); ok && prefix.Contains(address.Unmap()) {
						candidate.gateway = true
						break
					}
				}
				candidates = append(candidates, candidate)
			}
		}
		return selectMobileLANAddress(candidates)
	}
	return ""
}
