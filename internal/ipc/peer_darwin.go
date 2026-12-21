package ipc

import (
	"golang.org/x/sys/unix"
	"os"
)

func sameUser(fd int) bool {
	u, e := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	return e == nil && u.Uid == uint32(os.Getuid())
}
