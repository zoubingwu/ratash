package service

import (
	"context"
	"encoding/binary"
	"net"
	"syscall"
)

func trialInterface(ctx context.Context) string {
	// Mihomo installs policy routes in a separate table. Read the main
	// table directly, without relying on iproute2 or changing policy.
	rib, err := syscall.NetlinkRIB(syscall.RTM_GETROUTE, syscall.AF_UNSPEC)
	if err != nil {
		return ""
	}
	messages, err := syscall.ParseNetlinkMessage(rib)
	if err != nil {
		return ""
	}
	var best trialRoute
	for _, msg := range messages {
		if ctx.Err() != nil {
			return ""
		}
		if msg.Header.Type != syscall.RTM_NEWROUTE {
			continue
		}
		var route syscall.RtMsg
		if _, err := binary.Decode(msg.Data, binary.NativeEndian, &route); err != nil ||
			route.Table != syscall.RT_TABLE_MAIN || route.Type != syscall.RTN_UNICAST || route.Dst_len != 0 || route.Src_len != 0 {
			continue
		}
		attrs, err := syscall.ParseNetlinkRouteAttr(&msg)
		if err != nil {
			continue
		}
		var index, metric uint32
		for _, attr := range attrs {
			if len(attr.Value) != 4 {
				continue
			}
			switch attr.Attr.Type {
			case syscall.RTA_OIF:
				index = binary.NativeEndian.Uint32(attr.Value)
			case syscall.RTA_PRIORITY:
				metric = binary.NativeEndian.Uint32(attr.Value)
			}
		}
		if link, err := net.InterfaceByIndex(int(index)); err == nil && link.Flags&(net.FlagUp|net.FlagLoopback) == net.FlagUp {
			best.consider(link.Name, route.Family == syscall.AF_INET6, uint64(metric))
		}
	}
	return best.name
}
