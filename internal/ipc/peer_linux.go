package ipc

import (
	"os"

	"golang.org/x/sys/unix"
)

func sameUser(fd int) bool {
	u, e := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	return e == nil && u.Uid == uint32(os.Getuid())
}
