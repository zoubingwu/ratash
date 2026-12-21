package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// Another launch or a manual install can replace a long-running tray app.
// Never apply a cached update over a different installation.
var desktopPath, _ = os.Executable()
var desktopFile, _ = os.Stat(desktopPath)

func sameDesktop() bool {
	f, err := os.Stat(desktopPath)
	return err == nil && desktopFile != nil && os.SameFile(desktopFile, f) &&
		f.Size() == desktopFile.Size() && f.ModTime().Equal(desktopFile.ModTime())
}

// The system launcher stays in the original installation. Only the desktop
// runs in a writable directory. Never copy the CLI, service or Core there.
func userDesktop(root string) string {
	installed, _ := releaseTarget()
	return filepath.Join(root, "desktop", "app", filepath.Base(installed))
}

func installedDesktop() bool {
	installed, _ := releaseTarget()
	return installed != "" && desktopPath == installed
}

func canUpdate() bool {
	if !sameDesktop() {
		return false
	}
	if installedDesktop() {
		return true
	}
	if runtime.GOOS == "darwin" || runtimeID == "" || elevated() {
		return false
	}
	return desktopPath == userDesktop(stateDir())
}

func launchDesktop(root string) bool {
	if runtime.GOOS == "darwin" || runtimeID == "" || !installedDesktop() || elevated() {
		return false
	}
	installed, _ := releaseTarget()
	target := userDesktop(root)
	// A full installation replaces any previous desktop, even on downgrade.
	if err := seedDesktop(installed, target, runtimeID+"-"+version); err != nil {
		return false
	}
	return startDesktop(target)
}

func seedDesktop(installed, target, base string) error {
	dir := filepath.Dir(target)
	stamp := filepath.Join(filepath.Dir(dir), "base")
	if b, err := os.ReadFile(stamp); err == nil && string(b) == base {
		if f, err := os.Lstat(target); err == nil && f.Mode().IsRegular() {
			return nil
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	src, err := os.Open(installed)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(dir, ".seed-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, src)
	if err == nil {
		err = tmp.Chmod(0700)
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), target); err != nil {
		return err
	}
	return os.WriteFile(stamp, []byte(base), 0600)
}
