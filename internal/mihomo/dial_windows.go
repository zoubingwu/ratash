package mihomo

import (
	"context"
	"net"

	"github.com/Microsoft/go-winio"
)

func dial(ctx context.Context, path string) (net.Conn, error) {
	return winio.DialPipeAccess(ctx, path, 0x12019b)
}
