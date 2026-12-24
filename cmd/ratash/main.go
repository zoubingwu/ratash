// Command ratash hosts the public CLI and the local service processes.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/zoubingwu/ratash/internal/cli"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/control"
	"github.com/zoubingwu/ratash/internal/lifecycle"
	"github.com/zoubingwu/ratash/internal/service"
)

type runtimeClient struct{ *service.Client }

func (c runtimeClient) ProcessLogs(put func(uint64, string, string, int64), skip func(uint64)) {
	logs, dropped := c.DrainLogs()
	if dropped > 0 {
		skip(dropped)
	}
	for _, r := range logs {
		put(r.Instance, r.Source, r.Message, r.Time)
	}
}

func (c runtimeClient) Apply(ctx context.Context, cfg *config.Config, root string, generation uint64) error {
	err := c.Client.Apply(ctx, cfg, root, generation)
	switch {
	case errors.Is(err, service.ErrTUNPermissionDenied):
		return control.ErrPermission
	case errors.Is(err, service.ErrTUNUnsupported):
		return control.ErrUnsupported
	default:
		return err
	}
}

func connect(ctx context.Context) (control.Runtime, error) {
	c, err := service.Dial(ctx)
	if err != nil {
		return nil, err
	}
	return runtimeClient{c}, nil
}

func attach(ctx context.Context, ticket string, check func(config.Endpoint, uint64, string) error) (control.Runtime, error) {
	c, err := service.Attach(ctx, ticket, check)
	if err != nil {
		return nil, err
	}
	return runtimeClient{c}, nil
}

func main() {
	if err := service.LaunchBundledCLI(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(5)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "__core-service", "__core-guardian":
			if service.Run(ctx, args) != nil {
				return 5
			}
			return 0
		case "__pause":
			if len(args) != 1 || !lifecycle.Pause(ctx) {
				return 5
			}
			return 0
		case "__resume":
			if len(args) != 1 || !lifecycle.Resume(ctx) {
				return 5
			}
			return 0
		case "__supervisor":
			if len(args) == 2 && args[1] == "--handoff" {
				if lifecycle.ServeSuccessor(ctx, connect, attach) != nil {
					return 5
				}
				return 0
			}
			if len(args) != 1 || lifecycle.Serve(ctx, connect, os.Stdout) != nil {
				return 5
			}
			return 0
		case "__refresh-geo":
			if len(args) != 1 {
				return 2
			}
			changed, e := service.RefreshGeo(ctx)
			if e != nil {
				return 5
			}
			if changed {
				fmt.Println("updated")
			} else {
				fmt.Println("current")
			}
			return 0
		}
	}
	return cli.Run(ctx, args, os.Stdin, os.Stdout, os.Stderr, lifecycle.Call, lifecycle.Follow)
}
