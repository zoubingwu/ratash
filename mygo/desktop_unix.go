//go:build darwin || linux

package main

import (
	"os"
	"syscall"
)

func elevated() bool { return os.Geteuid() == 0 || os.Geteuid() != os.Getuid() }

func startDesktop(path string) bool {
	return syscall.Exec(path, append([]string{path}, os.Args[1:]...), os.Environ()) == nil
}
