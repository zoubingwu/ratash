package ipc

import (
	"golang.org/x/sys/unix"
	"os"
)

func sameUser(fd int) bool {
	u, e := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	return e == nil && u.Uid == uint32(os.Getuid())
}
