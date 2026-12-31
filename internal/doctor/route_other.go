//go:build !darwin

package doctor

import (
	"context"
	"net/netip"
)

const routesAvailable = false

func route(context.Context, netip.Addr) string              { return "" }
func resolvers(context.Context, string) ([]netip.Addr, DNS) { return nil, DNS{} }
