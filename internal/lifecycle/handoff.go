package lifecycle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"time"

	"github.com/zoubingwu/ratash"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/control"
	"github.com/zoubingwu/ratash/internal/ipc"
)

func newerRelease(current, previous string) bool {
	parse := func(raw string) []uint32 {
		var a, b, c uint32
		if _, err := fmt.Sscanf(raw, "%d.%d.%d", &a, &b, &c); err != nil || fmt.Sprintf("%d.%d.%d", a, b, c) != raw {
			return nil
		}
		return []uint32{a, b, c}
	}
	a, b := parse(current), parse(previous)
	return a != nil && b != nil && slices.Compare(a, b) > 0
}

type Attach func(context.Context, string, func(config.Endpoint, uint64, string) error) (control.Runtime, error)

// ServeSuccessor runs in the new signed helper. Keep the lifecycle lease until the
// replacement has published its IPC listeners. Disconnect waits on this lease.
func ServeSuccessor(parent context.Context, open func(context.Context) (control.Runtime, error), attach Attach) error {
	if runtime.GOOS != "darwin" {
		return os.ErrInvalid
	}
	root, err := Root()
	if err != nil {
		return err
	}
	gate, err := acquire(root, "lifecycle")
	if err != nil {
		return err
	}
	defer gate.Close()
	o, err := readOwner(root)
	if err != nil || !o.alive() || !connectionRequested(root) || !newerRelease(ratash.Version, o.Release) {
		return os.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	core, _ := query(ctx, root)["core"].(object)
	instance, ok := core["instance_generation"].(json.Number)
	if !ok || core["lifecycle"] != "ready" {
		return os.ErrInvalid
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	ticket := hex.EncodeToString(nonce[:])
	go func() {
		// The service acknowledgement decides ownership. The incumbent can
		// close its IPC listener immediately after releasing the runtime.
		_, _ = ipc.Call(ctx, controlPath(root), "handoff", object{
			"pid": o.Process.PID, "start_identity": o.Process.Start, "instance_token": o.Token,
			"instance_generation": instance, "ticket": ticket,
		})
	}()
	var adoption *control.Adoption
	r, err := attach(ctx, ticket, func(ep config.Endpoint, generation uint64, digest string) error {
		var err error
		adoption, err = control.InspectRuntime(ctx, root, ep, generation, digest)
		return err
	})
	if err != nil {
		return err
	}
	defer r.Close()
	cancel()
	deadline := time.Now().Add(15 * time.Second)
	for {
		lease, err := acquire(root, "supervisor")
		if err == nil {
			defer lease.Close()
			return serve(parent, root, io.Discard, func(ctx context.Context) (*control.Supervisor, error) {
				return adoption.Start(ctx, root, open, r)
			}, func() { gate.Close() })
		}
		if !errors.Is(err, os.ErrExist) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}
