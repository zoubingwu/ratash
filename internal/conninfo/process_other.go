//go:build !darwin

package conninfo

import (
	"context"
	"net/netip"
)

type Owners struct{}

func (*Owners) Name(context.Context, string, netip.AddrPort, netip.AddrPort) string { return "" }
