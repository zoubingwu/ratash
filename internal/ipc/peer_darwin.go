package ipc

import (
	"os"

	"golang.org/x/sys/unix"
)

func sameUser(fd int) bool {
	u, e := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	return e == nil && u.Uid == uint32(os.Getuid())
}
