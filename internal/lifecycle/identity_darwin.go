package lifecycle

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func identity(pid int) string {
	p, e := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if e != nil || p == nil || int(p.Proc.P_pid) != pid || p.Proc.P_stat == 5 {
		return ""
	}
	t := p.Proc.P_starttime
	return fmt.Sprintf("%d.%06d", t.Sec, t.Usec)
}
