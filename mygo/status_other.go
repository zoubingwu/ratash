//go:build !darwin || !cgo

package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
)

func (*packet) waitForChange(context.Context, *subscription, time.Duration) error { return nil }

func openAtLogin() bool { return mygo.App.OpenAtLogin() }
