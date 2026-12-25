package service

import (
	"context"
	"unsafe"

	"golang.org/x/sys/windows"
)

func trialInterface(ctx context.Context) string {
	var routes *windows.MibIpForwardTable2
	if windows.GetIpForwardTable2(windows.AF_UNSPEC, &routes) != nil {
		return ""
	}
	// IP Helper owns this variable-length table and requires the original pointer.
	defer windows.FreeMibTable(unsafe.Pointer(routes))
	var best trialRoute
	for _, row := range routes.Rows() {
		if ctx.Err() != nil {
			return ""
		}
		if row.DestinationPrefix.PrefixLength != 0 || row.Loopback != 0 {
			continue
		}
		link := windows.MibIfRow2{InterfaceLuid: row.InterfaceLuid}
		ip := windows.MibIpInterfaceRow{InterfaceLuid: row.InterfaceLuid, Family: row.DestinationPrefix.Prefix.Family}
		if windows.GetIfEntry2Ex(windows.MibIfTableNormalWithoutStatistics, &link) == nil && windows.GetIpInterfaceEntry(&ip) == nil {
			best.considerAdapter(&link, &ip, row.Metric)
		}
	}
	return best.name
}

func (r *trialRoute) considerAdapter(link *windows.MibIfRow2, ip *windows.MibIpInterfaceRow, metric uint32) {
	// Wintun installs its own low-metric default. Match Mihomo's
	// interface monitor by excluding IF_TYPE_PROP_VIRTUAL.
	const propVirtual = 53
	if link.OperStatus != windows.IfOperStatusUp || ip.Connected == 0 || link.Type == propVirtual || link.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK {
		return
	}
	r.consider(windows.UTF16ToString(link.Alias[:]), ip.Family == windows.AF_INET6, uint64(metric)+uint64(ip.Metric))
}
