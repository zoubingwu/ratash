package service

import (
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	corePath    = "/usr/local/lib/ratash/" + coreName
	socketPath  = "/run/ratash/core-service.sock"
	runtimeRoot = "/var/lib/ratash/runtime"
)

var installedGeo = geoStore{"/usr/local/share/ratash/geodata", "/var/lib/ratash/geo-cache-v1"}

func validInstall() bool { return true }
func preflight() error {
	// Opening and closing the device without TUNSETIFF creates no interface.
	f, e := os.OpenFile("/dev/net/tun", os.O_RDWR, 0)
	if os.IsNotExist(e) {
		return ErrTUNUnsupported
	}
	if e != nil {
		return ErrTUNPermissionDenied
	}
	return f.Close()
}
func processStart(pid int) uint64 {
	data, e := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if e != nil {
		return 0
	}
	// The parenthesized comm field can itself contain spaces and parentheses.
	i := strings.LastIndexByte(string(data), ')')
	fields := strings.Fields(string(data[i+1:]))
	if i < 0 || len(fields) < 20 || fields[0] == "Z" {
		return 0
	}
	start, _ := strconv.ParseUint(fields[19], 10, 64)
	return start
}
func peerPID(fd int, uid uint32, cli os.FileInfo) int {
	cred, e := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if e != nil || cred.Uid != uid || cred.Pid <= 0 {
		return 0
	}
	pid := int(cred.Pid)
	if cli != nil {
		path := "/proc/" + strconv.Itoa(pid) + "/exe"
		fi, e := os.Stat(path)
		if e != nil || !os.SameFile(fi, cli) {
			return 0
		}
		link, e := os.Readlink(path)
		if e != nil || link != cliPath {
			return 0
		}
	}
	return pid
}
