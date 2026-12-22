package main

import (
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

func canReplaceDesktop() bool { return !installedDesktop() }

func startDesktop(path string) bool {
	cmd := exec.Command(path, os.Args[1:]...)
	cmd.Dir = filepath.Dir(path)
	if cmd.Start() != nil {
		return false
	}
	_ = cmd.Process.Release()
	return true
}
