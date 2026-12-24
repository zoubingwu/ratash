//go:build linux || darwin

package lifecycle

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// MyGo can create the macOS state root as 0755. Other users may
// traverse it, but must not be able to replace leases or the IPC socket.
func validStateRoot(_ string, info os.FileInfo) bool {
	mode := info.Mode().Perm()
	return info.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid()) && mode&0700 == 0700 && mode&0022 == 0
}

func private(info os.FileInfo) bool {
	return info.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid()) && info.Mode().Perm()&0077 == 0
}

func lock(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EWOULDBLOCK {
		return os.ErrExist
	}
	return err
}

func background(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
