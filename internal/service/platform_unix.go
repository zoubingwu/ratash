//go:build darwin || linux

package service

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const cliPath = "/usr/local/bin/ratash"
const coreName = "ratash-mihomo"

func ownerID(fi os.FileInfo) uint32 { return fi.Sys().(*syscall.Stat_t).Uid }
func trusted(fi os.FileInfo) bool   { return ownerID(fi) == 0 && fi.Mode().Perm()&0022 == 0 }
func controller(dir string) string  { return filepath.Join(dir, rand.Text()+".sock") }

func runInstalled(ctx context.Context, args []string) error {
	if os.Geteuid() != 0 || len(args) != 8 || args[0] != "--owner-uid" || args[2] != "--socket" || args[3] != socketPath || args[4] != "--runtime-root" || args[5] != runtimeRoot || args[6] != "--mihomo" || args[7] != corePath {
		return os.ErrPermission
	}
	uid, e := strconv.ParseUint(args[1], 10, 32)
	if e != nil || uid == 0 || uid >= 1<<32-1 {
		return os.ErrInvalid
	}
	syscall.Umask(0077)
	return (&server{uid: uint32(uid)}).serve(ctx, func() {})
}

func (s *server) listen() (net.Listener, error) {
	dir := filepath.Dir(socketPath)
	// The system /var/run directory on macOS belongs to root:daemon and
	// allows that system group to create the service's private subdirectory.
	parent, e := os.Lstat(filepath.Dir(dir))
	if e != nil || !parent.IsDir() || ownerID(parent) != 0 || parent.Mode().Perm()&0002 != 0 {
		return nil, os.ErrPermission
	}
	if e = os.Mkdir(dir, 0711); e != nil && !os.IsExist(e) {
		return nil, e
	}
	if requireDirectory(dir) != nil || os.Chmod(dir, 0711) != nil {
		return nil, os.ErrPermission
	}
	if fi, e := os.Lstat(socketPath); e == nil {
		if fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0600 || ownerID(fi) != s.uid {
			return nil, os.ErrPermission
		}
		live, e := net.DialTimeout("unix", socketPath, time.Second)
		if e == nil {
			live.Close()
			return nil, os.ErrExist
		}
		if !errors.Is(e, syscall.ECONNREFUSED) {
			return nil, e
		}
		current, e := os.Lstat(socketPath)
		if e != nil || !os.SameFile(fi, current) {
			return nil, os.ErrPermission
		}
		if e = os.Remove(socketPath); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	listener, e := net.Listen("unix", socketPath)
	if e != nil {
		return nil, e
	}
	if e = grantController(socketPath, s.uid); e != nil {
		listener.Close()
		return nil, e
	}
	return listener, nil
}

func grantController(path string, uid uint32) error {
	fi, e := os.Lstat(path)
	if e != nil || fi.Mode()&os.ModeSocket == 0 || ownerID(fi) != 0 && ownerID(fi) != uid {
		return os.ErrPermission
	}
	if e = os.Chmod(path, 0600); e != nil {
		return e
	}
	if e = os.Chown(path, int(uid), -1); e != nil {
		return e
	}
	actual, e := os.Lstat(path)
	if e != nil || !os.SameFile(fi, actual) || actual.Mode().Perm() != 0600 || ownerID(actual) != uid {
		return os.ErrPermission
	}
	return nil
}
func removeController(path string, uid uint32) error {
	fi, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || fi.Mode()&os.ModeSocket == 0 || ownerID(fi) != 0 && ownerID(fi) != uid {
		return os.ErrPermission
	}
	return os.Remove(path)
}

func peer(c net.Conn, uid uint32, cli os.FileInfo) (identity, error) {
	raw, e := c.(*net.UnixConn).SyscallConn()
	if e != nil {
		return identity{}, e
	}
	var pid int
	e = raw.Control(func(fd uintptr) { pid = peerPID(int(fd), uid, cli) })
	if e != nil || pid <= 0 {
		return identity{}, os.ErrPermission
	}
	start := processStart(pid)
	if start == 0 && uid != 0 {
		return identity{}, os.ErrPermission
	}
	return identity{1, pid, start}, nil
}
func (s *server) authorize(c net.Conn) (identity, error) {
	peerID, e := peer(c, s.uid, s.cli)
	if e != nil {
		return identity{}, e
	}
	fi, e := os.Lstat(cliPath)
	if e != nil || !fi.Mode().IsRegular() || !trusted(fi) || !os.SameFile(fi, s.cli) {
		return identity{}, os.ErrPermission
	}
	return peerID, nil
}
func connect(ctx context.Context) (net.Conn, error) {
	if requireDirectory(filepath.Dir(socketPath)) != nil {
		return nil, os.ErrPermission
	}
	fi, e := os.Lstat(socketPath)
	if e != nil || fi.Mode()&os.ModeSocket == 0 || ownerID(fi) != uint32(os.Geteuid()) || fi.Mode().Perm() != 0600 {
		return nil, os.ErrPermission
	}
	c, e := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", socketPath)
	if e != nil {
		return nil, e
	}
	// The root-owned directory prevents the socket's desktop owner from
	// replacing it. Also verify that the listening peer is actually root.
	if _, e = peer(c, 0, nil); e != nil {
		c.Close()
		return nil, e
	}
	return c, nil
}

func trialEnvironment() ([]string, error) { return cleanEnvironment(), nil }
func cleanEnvironment() []string {
	return []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=/var/empty", "LANG=en_US.UTF-8"}
}
func configureCommand(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func containGuardian() error         { signal.Ignore(syscall.SIGPIPE); return nil }
func terminate(p *os.Process)        { p.Signal(syscall.SIGTERM) }
