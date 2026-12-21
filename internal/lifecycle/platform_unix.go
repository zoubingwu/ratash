//go:build linux || darwin

package lifecycle

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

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
