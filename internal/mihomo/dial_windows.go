package mihomo

import (
	"context"
	"github.com/Microsoft/go-winio"
	"net"
)

func dial(ctx context.Context, path string) (net.Conn, error) {
	return winio.DialPipeAccess(ctx, path, 0x12019b)
}
