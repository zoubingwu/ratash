package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"syscall"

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
		return nil, errContact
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

func gone(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err == nil {
		windows.CloseHandle(h)
	}
	return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
}

func background(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
