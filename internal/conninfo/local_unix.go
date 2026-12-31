//go:build !windows

package conninfo

import "os/exec"

func configureCommand(*exec.Cmd) {}
