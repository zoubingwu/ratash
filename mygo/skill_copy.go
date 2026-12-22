package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Windows copies the skill without requiring permission to create symlinks.
// Only copies created by Install carry the last installed file digests.
const skillStamp = ".ratash-sha256"

func (files skillFiles) stamp() string {
	var stamp strings.Builder
	for _, data := range files {
		fmt.Fprintf(&stamp, "%x\n", sha256.Sum256([]byte(data)))
	}
	return stamp.String()
}

func installSkillCopy(target string, bundle skillFiles) error {
	tmp, err := os.MkdirTemp(filepath.Dir(target), ".ratash-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Mkdir(filepath.Join(tmp, "agents"), 0o755); err != nil {
		return err
	}
	if err := writeSkillCopy(tmp, skillFiles{}, bundle); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func syncSkillCopy(target string, bundle skillFiles) (bool, error) {
	// Leave manual copies, links and redirected subdirectories alone.
	for _, dir := range []string{target, filepath.Join(target, "agents")} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return false, nil
		}
	}
	path := filepath.Join(target, skillStamp)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return false, errors.New("Could not read the Ratash skill installation record.")
	}
	data, err := readSmall(path)
	if err != nil {
		return false, err
	}
	previous := strings.Fields(string(data))
	if len(previous) != len(skillNames) {
		return false, errors.New("The Ratash skill installation record is invalid.")
	}
	for _, name := range skillNames {
		info, err := os.Lstat(filepath.Join(target, name))
		if err != nil || !info.Mode().IsRegular() {
			return false, errors.New("The Ratash skill installation is incomplete.")
		}
	}
	current, err := readSkill(target)
	if err != nil {
		return false, err
	}
	if current == bundle && string(data) == bundle.stamp() {
		return true, nil
	}

	// A restart can resume after a partial update. Check every file before
	// writing anything and accept only the old or incoming contents.
	for i, digest := range strings.Fields(current.stamp()) {
		if current[i] != bundle[i] && previous[i] != digest {
			return false, errors.New("The Ratash skill has local changes. Automatic updates are paused.")
		}
	}
	if err := writeSkillCopy(target, current, bundle); err != nil {
		return false, err
	}
	return true, nil
}

func writeSkillCopy(dir string, current, bundle skillFiles) error {
	for i, name := range skillNames {
		if current[i] != bundle[i] {
			if err := replaceSkillFile(filepath.Join(dir, name), bundle[i]); err != nil {
				return err
			}
		}
	}
	return replaceSkillFile(filepath.Join(dir, skillStamp), bundle.stamp())
}

func replaceSkillFile(path, data string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ratash-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
