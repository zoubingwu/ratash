//go:build darwin || linux

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

func elevated() bool { return os.Geteuid() == 0 || os.Geteuid() != os.Getuid() }

func canReplaceDesktop() bool {
	if runtime.GOOS != "darwin" {
		return !installedDesktop()
	}
	// MyGo probes the parent. Moving the bundle to a different directory
	// on macOS also requires write access to the bundle itself.
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(desktopPath)))
	return unix.Access(bundle, unix.W_OK|unix.X_OK) == nil &&
		unix.Access(filepath.Join(bundle, "Contents/Helpers/ratash"), unix.X_OK) == nil
}

func startDesktop(path string) bool {
	return syscall.Exec(path, append([]string{path}, os.Args[1:]...), os.Environ()) == nil
}
