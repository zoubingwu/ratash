//go:build darwin || linux

// Command benchmark measures the Go control plane against isolated fixtures.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGHUP, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: benchmark generate|smoke|collect|capture|validate <arguments>")
	}
	if args[0] == "fixture" && len(args) == 2 {
		return fixtureChild(ctx, args[1])
	}
	w, e := generate()
	if e != nil {
		return e
	}
	switch args[0] {
	case "generate":
		if len(args) == 2 {
			return w.save(args[1])
		}
	case "validate":
		if len(args) == 2 || len(args) == 3 && args[2] == "--require-approved" {
			return validate(args[1], w, len(args) == 3)
		}
	case "collect", "capture":
		if args[0] == "collect" && len(args) != 4 || args[0] == "capture" && len(args) != 5 {
			break
		}
		if e = validate(metadataPath, w, false); e != nil {
			return e
		}
		if e = w.verify(args[1]); e != nil {
			return e
		}
		if args[0] == "capture" {
			return capture(w, args[2], args[3], args[4])
		}
		s, e := collect(ctx, args[2], w, false)
		if e != nil {
			return e
		}
		if e = s.check(false); e != nil {
			return e
		}
		return save(args[3], s)
	case "smoke":
		if len(args) != 2 {
			break
		}
		if err := validate(metadataPath, w, false); err != nil {
			return err
		}
		s, err := collect(ctx, args[1], w, true)
		if err != nil {
			return err
		}
		if err = s.check(true); err != nil {
			return err
		}
		fmt.Printf("Release smoke passed with %d Profiles, %d Nodes, %d rules and %.0f concurrent probes.\n", profiles, nodes, rules, s.Measurements["probe_peak_concurrency"])
		return nil
	}
	return errors.New("invalid benchmark arguments")
}
