package conninfo

import (
	"context"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type endpoints struct {
	network     string
	local, peer netip.AddrPort
}

// Owners samples the socket table once per requested snapshot, never on
// the connection path. Only an exact connected socket can establish a PID.
type Owners struct {
	sockets map[endpoints]int
	names   map[int]string
}

func (o *Owners) Name(ctx context.Context, network string, local, peer netip.AddrPort) string {
	if o.sockets == nil {
		raw := readLocal(ctx, 300*time.Millisecond, "/usr/sbin/netstat", "-nvW", "-f", "inet6")
		o.sockets = socketOwners(string(raw))
		o.names = map[int]string{}
	}
	pid := o.sockets[endpoints{network, local, peer}]
	if pid <= 0 {
		return ""
	}
	if name, ok := o.names[pid]; ok {
		return name
	}
	if len(o.names) >= 256 {
		return ""
	}
	var name string
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err == nil && info != nil && int(info.Proc.P_pid) == pid && int(info.Eproc.Ucred.Uid) == os.Geteuid() {
		name = strings.ToValidUTF8(unix.ByteSliceToString(info.Proc.P_comm[:]), "")
	}
	o.names[pid] = name
	return name
}

func socketOwners(out string) map[endpoints]int {
	result := map[endpoints]int{}
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) < 12 {
			continue
		}
		// TCP has a state column before the byte counts and water marks.
		pidIndex := 9
		switch fields[0] {
		case "tcp6":
			if fields[5] != "ESTABLISHED" {
				continue
			}
			pidIndex++
		case "udp6":
		default:
			continue
		}
		local, peer := socketAddress(fields[3]), socketAddress(fields[4])
		if !local.IsValid() || !peer.IsValid() {
			continue
		}
		pid, err := strconv.Atoi(fields[pidIndex])
		if err != nil || pid <= 0 {
			continue
		}
		key := endpoints{fields[0][:3], local, peer}
		if previous, ok := result[key]; ok && previous != pid {
			pid = 0
		}
		result[key] = pid
	}
	return result
}

func socketAddress(s string) netip.AddrPort {
	if i := strings.LastIndexByte(s, '.'); i > 0 {
		addr, err := netip.ParseAddr(s[:i])
		port, e := strconv.ParseUint(s[i+1:], 10, 16)
		if err == nil && e == nil && addr.Is6() && port > 0 {
			return netip.AddrPortFrom(addr, uint16(port))
		}
	}
	return netip.AddrPort{}
}
