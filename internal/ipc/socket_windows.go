package ipc

import (
	"context"
	"crypto/sha256"

	"fmt"
	"net"
	"os"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func connect(ctx context.Context, path string) (net.Conn, error) {
	name := fmt.Sprintf(`\\.\pipe\ratash-%x`, sha256.Sum256([]byte(path)))
	c, err := winio.DialPipeContext(ctx, name)
	if err != nil {
		return nil, err
	}
	var pid uint32
	file, ok := c.(interface{ Fd() uintptr })
	if !ok || windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &pid) != nil || !owned(pid) {
		c.Close()
		return nil, os.ErrPermission
	}
	return c, nil
}

func owned(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return false
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && me.User.Sid.Equals(user.User.Sid)
}

func Listen(path string) (net.Listener, error) {
	me, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return nil, e
	}
	name := fmt.Sprintf(`\\.\pipe\ratash-%x`, sha256.Sum256([]byte(path)))
	return winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;" + me.User.Sid.String() + ")", InputBufferSize: 65536, OutputBufferSize: 65536})
}
func authorized(c net.Conn) bool {
	var pid uint32
	f, ok := c.(interface{ Fd() uintptr })
	return ok && windows.GetNamedPipeClientProcessId(windows.Handle(f.Fd()), &pid) == nil && owned(pid)
}
