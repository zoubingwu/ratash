package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/zoubingwu/ratash/mygo/internal/manifest"
)

func nativeEnabled() bool {
	// Never let MyGo replace a protected launcher or a system directory.
	return !elevated() && (runtime.GOOS == "darwin" || !installedDesktop()) && mygo.Updater.Enabled()
}

func validFeed(f manifest.Feed) bool {
	base := releases + "/download/v" + f.Version + "/ratash-desktop-"
	valid := func(a manifest.Asset, name string) bool {
		return a.URL == base+name && a.Size > 0 && a.Size <= 128<<20 && a.Signature != ""
	}
	if f.From != "" || !valid(f.Asset, f.Version+"-"+platform+".tar.gz") {
		return false
	}
	for _, d := range f.Deltas {
		if _, err := stable(d.From); err != nil || !valid(d, d.From+"-to-"+f.Version+"-"+platform+".delta") {
			return false
		}
	}
	return true
}

// The signed, tag-pinned feed is also MyGo's only source. Cache the selected
// file before quitting so that installation never waits on a network request
// and MyGo's macOS replacement helper only runs as the process exits.
type desktopUpdate struct {
	feed             manifest.Feed
	update           *mygo.Update
	file, url, retry string
}

func (u *desktopUpdate) Manifest(context.Context, bool) (io.ReadCloser, error) {
	b, err := json.Marshal(u.feed)
	return io.NopCloser(bytes.NewReader(b)), err
}

func (u *desktopUpdate) Open(_ context.Context, url string) (io.ReadCloser, error) {
	if url != u.url {
		return nil, verificationFailed
	}
	return os.Open(u.file)
}

func stageDesktop(ctx context.Context, root string, feed manifest.Feed, progress func(int)) (*desktopUpdate, error) {
	dir := filepath.Join(root, "updates")
	if os.MkdirAll(dir, 0700) != nil {
		return nil, diskError
	}
	u := &desktopUpdate{feed: feed, retry: filepath.Join(dir, "retry-desktop")}
	last, _ := os.ReadFile(u.retry)
	if string(last) != feed.Version {
		for _, d := range feed.Deltas {
			if d.From == version && d.Size < feed.Size {
				if err := u.fetch(ctx, dir, d, progress); err == nil {
					break
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
			}
		}
	}
	if u.file == "" {
		// A failed or inapplicable delta needs only the desktop archive.
		u.feed.Deltas = nil
		if err := u.fetch(ctx, dir, feed.Asset, progress); err != nil {
			return nil, err
		}
	}
	mygo.Updater.SetSource(u)
	up, err := mygo.Updater.Check(ctx)
	mygo.Updater.SetSource(nil)
	if err != nil || up == nil || up.Version != feed.Version || ctx.Err() != nil {
		os.Remove(u.file)
		return nil, invalidRelease
	}
	u.update = up
	return u, nil
}

func (u *desktopUpdate) fetch(ctx context.Context, dir string, a manifest.Asset, progress func(int)) error {
	f, err := os.CreateTemp(dir, "mygo-*")
	if err != nil {
		return diskError
	}
	sum, err := downloadFile(ctx, a.URL, f, a.Size, progress)
	if err == nil && !manifest.VerifyAsset(sum, a.Signature) {
		err = verificationFailed
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	u.file, u.url = f.Name(), a.URL
	return nil
}

func (u *desktopUpdate) install() {
	defer os.Remove(u.file)
	if !sameDesktop() {
		return
	}
	// MyGo verifies the cached bytes again and applies the patch against
	// the actual installation. A changed base can only be noticed here.
	if err := u.update.Install(context.Background(), nil); err != nil {
		if u.url != u.feed.URL {
			_ = os.WriteFile(u.retry, []byte(u.feed.Version), 0600)
		}
		return
	}
	os.Remove(u.retry)
}
