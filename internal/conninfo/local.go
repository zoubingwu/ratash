package conninfo

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"time"
)

type output struct{ buf bytes.Buffer }

func (o *output) Write(p []byte) (int, error) {
	if o.buf.Len()+len(p) > 4<<20 {
		return 0, io.ErrShortBuffer
	}
	return o.buf.Write(p)
}

// Local tools use fixed arguments, numeric addresses and bounded output.
// Missing or unavailable tools should never interrupt a connection list.
func readLocal(ctx context.Context, timeout time.Duration, path string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	configureCommand(cmd)
	// Do not forward credentials or proxy variables from the Supervisor.
	cmd.Env = []string{"LC_ALL=C", "TAILSCALE_BE_CLI=1"}
	for _, key := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "ProgramData", "SystemRoot"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.WaitDelay = 100 * time.Millisecond
	var out output
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return nil
	}
	return out.buf.Bytes()
}
