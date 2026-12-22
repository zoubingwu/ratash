package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

const skillDir = ".agents/skills/ratash"

func bundledSkill() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files\Ratash\skills\ratash`
	}
	return "/usr/local/share/ratash/skills/ratash"
}

func configureSkill(source, target string, install bool) (bool, error) {
	_, err := os.Lstat(target)
	missing := errors.Is(err, os.ErrNotExist)
	if missing && !install {
		return false, nil
	}
	if err != nil && !missing {
		return false, err
	}

	bundle, err := readSkill(source)
	if err != nil {
		return false, errors.New("The bundled skill is missing or unreadable. Reinstall Ratash to restore it.")
	}
	if missing {
		if err := installSkill(source, target); err != nil {
			return false, err
		}
	}

	// Recognize manual copies as well as links. Never replace an existing skill.
	current, err := readSkill(target)
	if err != nil || current != bundle {
		return false, errors.New("Move the existing skill aside to install the bundled version.")
	}
	return true, nil
}

func readSkill(dir string) ([2]string, error) {
	var files [2]string
	for i, name := range [...]string{"SKILL.md", "agents/openai.yaml"} {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return files, os.ErrInvalid
		}
		data, err := readSmall(path)
		if err != nil || len(data) == 0 {
			return files, os.ErrInvalid
		}
		files[i] = string(data)
	}
	return files, nil
}

func installSkill(source, target string) error {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return os.Symlink(source, target)
	}

	// Windows may require elevation for symlinks. Publish only a complete copy.
	tmp, err := os.MkdirTemp(parent, ".ratash-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.CopyFS(tmp, os.DirFS(source)); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}
