package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

type favorite struct {
	Profile string `json:"profile"`
	GroupID string `json:"groupId"`
	ID      string `json:"id"`
}

type recent struct {
	favorite
	Group string `json:"group"`
	Name  string `json:"name"`
}

type preferences struct {
	MenuBar    bool       `json:"menuBarIcon"`
	Speed      bool       `json:"speed"`
	Traffic    bool       `json:"traffic"`
	Appearance string     `json:"appearance"`
	Favorites  []favorite `json:"favorites"`
	Recent     []recent   `json:"recent"`
}

func defaults() preferences { return preferences{MenuBar: true, Traffic: true, Appearance: "system"} }

func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if len(b) > 4<<20 {
		return nil, errReply
	}
	return b, err
}

// Import the latest complete desktop.v1 value once. The NSH store and its
// append log remain exclusively owned by NSH, including during side-by-side use.
func legacyPrefs() (data []byte, err error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "linux" {
		base = os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, e := os.UserHomeDir()
			if e != nil {
				return nil, e
			}
			base = filepath.Join(home, ".local/share")
		}
	}
	dir := filepath.Join(base, "io.ratash.desktop")
	snapshot, err := readSmall(filepath.Join(dir, "storage.json"))
	if err != nil {
		return nil, err
	}
	var entries map[string]string
	if len(snapshot) > 0 && json.Unmarshal(snapshot, &entries) != nil {
		return nil, errReply
	}
	const key = "desktop.v1"
	value := entries[key]
	log, err := readSmall(filepath.Join(dir, "storage.log"))
	if err != nil {
		return nil, err
	}
	for line := range bytes.Lines(log) {
		var op []string
		if line[len(line)-1] != '\n' || json.Unmarshal(line, &op) != nil {
			break
		}
		switch {
		case len(op) == 3 && op[0] == "set" && op[1] == key:
			value = op[2]
		case len(op) == 2 && op[0] == "remove" && op[1] == key, len(op) == 1 && op[0] == "clear":
			value = ""
		}
	}
	return []byte(value), nil
}

func loadPrefs(path string) (preferences, error) {
	p := defaults()
	data, err := readSmall(path)
	if err == nil && data == nil {
		data, err = legacyPrefs()
	}
	if err != nil {
		return p, err
	}
	if len(data) > 0 && json.Unmarshal(data, &p) != nil {
		return defaults(), errReply
	}
	if p.Appearance != "dark" && p.Appearance != "light" {
		p.Appearance = "system"
	}
	if runtime.GOOS != "darwin" {
		p.MenuBar = true
	}
	p.Favorites = slices.Clip(p.Favorites[:min(256, len(p.Favorites))])
	p.Recent = slices.Clip(p.Recent[:min(24, len(p.Recent))])
	return p, nil
}

func savePrefs(path string, p preferences) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".prefs-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (d *desktop) save() {
	d.prefsVersion++
	d.syncTray()
	if d.saves == nil {
		return
	}
	// A single writer coalesces pending preferences. The slices are immutable.
	select {
	case <-d.saves:
	default:
	}
	d.saves <- d.prefs
}

func (d *desktop) remember(entry recent) {
	rows := []recent{entry}
	for _, r := range d.prefs.Recent {
		if r.favorite != entry.favorite && len(rows) < 24 {
			rows = append(rows, r)
		}
	}
	d.prefs.Recent = rows
	d.save()
}

func (d *desktop) star(f favorite) {
	rows := slices.Clone(d.prefs.Favorites)
	if i := slices.Index(rows, f); i >= 0 {
		rows = slices.Delete(rows, i, i+1)
	} else {
		rows = append([]favorite{f}, rows[:min(255, len(rows))]...)
	}
	d.prefs.Favorites = rows
	d.save()
	if d.favoritesOnly {
		d.sortNodes(true)
	}
}
