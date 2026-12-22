package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

const skillDir = ".agents/skills/ratash"

type skillAction int

const (
	skillCheck skillAction = iota
	skillInstall
	skillSync
)

var skillNames = [...]string{"SKILL.md", "agents/openai.yaml"}

type skillFiles [len(skillNames)]string

func bundledSkill() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files\Ratash\skills\ratash`
	}
	return "/usr/local/share/ratash/skills/ratash"
}

func configureSkill(source, target string, action skillAction) (bool, error) {
	_, err := os.Lstat(target)
	missing := errors.Is(err, os.ErrNotExist)
	if missing && action != skillInstall {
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
		if err := installSkill(source, target, bundle); err != nil {
			return false, err
		}
	}

	if action == skillSync {
		return syncSkillCopy(target, bundle)
	}
	current, err := readSkill(target)
	if err != nil || current != bundle {
		return false, errors.New("Move the existing skill aside to install the bundled version.")
	}
	return true, nil
}

func readSkill(dir string) (skillFiles, error) {
	var files skillFiles
	for i, name := range skillNames {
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

func installSkill(source, target string, bundle skillFiles) error {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return os.Symlink(source, target)
	}

	return installSkillCopy(target, bundle)
}
