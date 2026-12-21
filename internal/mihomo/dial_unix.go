//go:build darwin || linux

package mihomo

import (
	"context"
	"net"
)

func dial(ctx context.Context, path string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", path)
}
