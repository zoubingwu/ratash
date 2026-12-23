//go:build ignore

// Built by desktop-feed.sh with the archive and patch codecs of the exact
// MyGo module linked by the desktop. No signing credentials are needed here.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/zoubingwu/ratash/mygo/internal/manifest"
	"github.com/zoubingwu/ratash/mygo/internal/update"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func previous(dir string) (r manifest.Release) {
	b, err := os.ReadFile(filepath.Join(dir, "desktop.json"))
	if os.IsNotExist(err) {
		return r
	}
	must(err)
	sig, err := os.ReadFile(filepath.Join(dir, "desktop.json.sig"))
	must(err)
	if !manifest.Verify(b, sig) {
		panic("Previous desktop manifest failed verification")
	}
	must(json.Unmarshal(b, &r))
	return r
}

func asset(dist, version, name string, write func(io.Writer) error) manifest.Asset {
	f, err := os.Create(filepath.Join(dist, name))
	must(err)
	must(write(f))
	must(f.Close())
	info, err := os.Stat(f.Name())
	must(err)
	return manifest.Asset{URL: "https://github.com/zoubingwu/ratash/releases/download/v" + version + "/" + name, Size: info.Size()}
}

func main() {
	dist, inputs, prior, id := os.Args[1], os.Args[2], os.Args[3], os.Args[4]
	path := filepath.Join(dist, "desktop.json")
	b, err := os.ReadFile(path)
	must(err)
	var r manifest.Release
	must(json.Unmarshal(b, &r))
	r.Runtime, r.Updates = id, map[string]manifest.Feed{}
	r.MacRuntime = os.Args[5]
	prev := previous(prior)
	for _, target := range []string{"darwin-arm64", "linux-amd64", "linux-arm64", "windows-amd64"} {
		id := r.RuntimeFor(target)
		dir := filepath.Join(inputs, target)
		name := "Ratash"
		switch target {
		case "darwin-arm64":
			name += ".app"
		case "windows-amd64":
			name += ".exe"
		}
		exe := filepath.Join(dir, name)
		if target == "darwin-arm64" {
			exe = filepath.Join(exe, "Contents/MacOS/Ratash")
		}
		data, e := os.ReadFile(exe)
		must(e)
		if len(id) != 64 || !bytes.Contains(data, []byte(id)) {
			panic("Desktop build does not match runtime inputs: " + target)
		}
		filename := "ratash-desktop-" + r.Version + "-" + target + ".tar.gz"
		feed := manifest.Feed{Version: r.Version, Asset: asset(dist, r.Version, filename, func(w io.Writer) error {
			return update.WriteArchive(w, dir, []string{name})
		})}
		if base, ok := prev.Updates[target]; ok && prev.RuntimeFor(target) == id && prev.Native == r.Native && base.Version == prev.Version && update.Compare(prev.Version, r.Version) < 0 {
			addDelta(&feed, base, target, inputs, prior, dist)
		}
		r.Updates[target] = feed
	}
	b, err = json.MarshalIndent(r, "", "  ")
	must(err)
	must(os.WriteFile(path, append(b, '\n'), 0644))
}

func addDelta(feed *manifest.Feed, base manifest.Feed, target, inputs, prior, dist string) {
	dir := filepath.Join(inputs, target)
	old := filepath.Join(inputs, "old-"+target)
	file := filepath.Join(prior, "ratash-desktop-"+base.Version+"-"+target+".tar.gz")
	f, e := os.Open(file)
	must(e)
	h := sha256.New()
	n, e := io.Copy(h, f)
	must(e)
	if n != base.Size || !manifest.VerifyAsset(h.Sum(nil), base.Signature) {
		panic("Invalid previous MyGo archive: " + target)
	}
	_, e = f.Seek(0, 0)
	must(e)
	must(update.ExtractArchive(f, old))
	must(f.Close())
	if target == "darwin-arm64" {
		old, dir = filepath.Join(old, "Ratash.app"), filepath.Join(dir, "Ratash.app")
	}
	delta := "ratash-desktop-" + base.Version + "-to-" + feed.Version + "-" + target + ".delta"
	d := asset(dist, feed.Version, delta, func(w io.Writer) error {
		return update.WriteDelta(w, base.Version, feed.Version, old, dir, nil)
	})
	if d.Size < feed.Size {
		f, e = os.Open(filepath.Join(dist, delta))
		must(e)
		must(update.ApplyDelta(f, d.Size, base.Version, feed.Version, old, filepath.Join(inputs, "check-"+target)))
		must(f.Close())
		d.From = base.Version
		feed.Deltas = []manifest.Asset{d}
		fmt.Printf("%s from %s: %d bytes instead of %d\n", target, d.From, d.Size, feed.Size)
	} else {
		must(os.Remove(filepath.Join(dist, delta)))
	}
}
