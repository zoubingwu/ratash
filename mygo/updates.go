package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/zoubingwu/ratash/mygo/internal/manifest"
)

const releases = "https://github.com/zoubingwu/ratash/releases"
const platform = runtime.GOOS + "-" + runtime.GOARCH

// Injected into all packaged desktops by build.py. An unconfigured build
// must never treat missing compatibility information as a match.
var runtimeID string

var (
	invalidRelease     = errors.New("The release information is incomplete or invalid.")
	verificationFailed = errors.New("The downloaded installer did not pass verification.")
	networkError       = errors.New("Could not reach GitHub Releases. Try again later.")
	diskError          = errors.New("Could not save the update. Check available disk space.")
)

type installer struct {
	manifest.Installer
	path string
	feed *manifest.Feed
}

type updater struct {
	phase, version, message string
	progress                int
	pkg                     *installer
	desktop                 *desktopUpdate
}

func (u updater) detail() string {
	switch u.phase {
	case "checking":
		return "Checking for updates…"
	case "downloading":
		return fmt.Sprintf("Downloading %s · %d%%", u.version, u.progress)
	case "ready":
		return u.version + " is ready. Administrator access required."
	case "staged":
		return u.version + " will be installed when you quit."
	case "installing":
		return "Restarting Ratash…"
	}
	return fallback(u.message, "Updates are downloaded automatically.")
}

func releaseTarget() (string, string) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		return "/Applications/Ratash.app/Contents/MacOS/Ratash", "aarch64-apple-darwin.pkg"
	case "linux/amd64":
		return "/usr/local/lib/ratash/desktop/Ratash", "x86_64-unknown-linux-gnu.tar.gz"
	case "linux/arm64":
		return "/usr/local/lib/ratash/desktop/Ratash", "aarch64-unknown-linux-gnu.tar.gz"
	case "windows/amd64":
		return `C:\Program Files\Ratash\desktop\Ratash.exe`, "x86_64-pc-windows-msvc.zip"
	}
	return "", ""
}

func stable(v string) ([3]uint64, error) {
	var parts [3]uint64
	fields := strings.Split(v, ".")
	if len(fields) != 3 {
		return parts, invalidRelease
	}
	for i, f := range fields {
		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != f {
			return parts, invalidRelease
		}
		parts[i] = n
	}
	return parts, nil
}

func metadata(ctx context.Context, url string, limit int64) ([]byte, error) {
	var b []byte
	err := fetch(ctx, url, 15*time.Second, func(r io.Reader) error {
		var err error
		b, err = io.ReadAll(io.LimitReader(r, limit+1))
		if err != nil {
			return networkError
		}
		if int64(len(b)) > limit {
			return invalidRelease
		}
		return nil
	})
	return b, err
}

// latest.json is only a discovery hint. The signed manifest binds the
// target version, runtime compatibility, MyGo feed and complete installers.
func check(ctx context.Context, currentVersion string) (string, *installer, error) {
	_, suffix := releaseTarget()
	if !canUpdate() {
		return "", nil, errors.New("Open the installed copy of Ratash to update it.")
	}
	var latest struct{ Version string }
	body, err := metadata(ctx, releases+"/latest/download/latest.json", 4096)
	if err != nil {
		return "", nil, err
	}
	if json.Unmarshal(body, &latest) != nil {
		return "", nil, invalidRelease
	}
	next, err := stable(latest.Version)
	if err != nil {
		return "", nil, err
	}
	current, err := stable(currentVersion)
	if err != nil {
		return "", nil, err
	}
	for i := range current {
		if next[i] < current[i] {
			return "", nil, nil
		}
		if next[i] > current[i] {
			break
		}
		if i == 2 {
			return "", nil, nil
		}
	}
	url := releases + "/download/v" + latest.Version + "/desktop.json"
	body, err = metadata(ctx, url, 1<<20)
	if err != nil {
		return "", nil, err
	}
	sig, err := metadata(ctx, url+".sig", 64)
	if err != nil {
		return "", nil, err
	}
	return selectUpdate(body, sig, latest.Version, suffix)
}

func selectUpdate(body, sig []byte, target, suffix string) (string, *installer, error) {
	if !manifest.Verify(body, sig) {
		return "", nil, verificationFailed
	}
	var release manifest.Release
	if json.Unmarshal(body, &release) != nil || release.Version != target {
		return "", nil, invalidRelease
	}
	return releaseFor(release, suffix, runtimeID)
}

func releaseFor(release manifest.Release, suffix, installedRuntime string) (string, *installer, error) {
	for _, full := range release.Installers {
		a := installer{Installer: full}
		if a.Name != "ratash-"+release.Version+"-"+suffix {
			continue
		}
		digest, err := hex.DecodeString(a.SHA256)
		if err != nil || len(digest) != sha256.Size || a.Size < 1 || a.Size > 256<<20 {
			return "", nil, invalidRelease
		}
		a.SHA256 = strings.ToLower(a.SHA256)
		if release.Native == "mygo-v1" && installedRuntime != "" && release.RuntimeFor(platform) == installedRuntime {
			feed := release.Updates[platform]
			if feed.Version != release.Version || !validFeed(feed) {
				return "", nil, invalidRelease
			}
			a.feed = &feed
		}
		return release.Version, &a, nil
	}
	return "", nil, invalidRelease
}

func (a installer) verified() bool {
	f, err := os.Open(a.path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != a.Size {
		return false
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, a.Size+1))
	return err == nil && n == a.Size && hex.EncodeToString(h.Sum(nil)) == a.SHA256
}

// downloadFile owns f and bounds both disk usage and progress notifications.
func downloadFile(ctx context.Context, url string, f *os.File, size int64, progress func(int)) ([]byte, error) {
	h := sha256.New()
	err := fetch(ctx, url, 5*time.Minute, func(r io.Reader) error {
		var buf [65536]byte
		var total int64
		last := 0
		for {
			n, e := r.Read(buf[:])
			total += int64(n)
			if total > size {
				return verificationFailed
			}
			if _, err := f.Write(buf[:n]); err != nil {
				return diskError
			}
			h.Write(buf[:n])
			if pct := int(total * 100 / size); pct > last {
				progress(pct)
				last = pct
			}
			if e == io.EOF {
				break
			}
			if e != nil {
				return networkError
			}
		}
		if total != size {
			return verificationFailed
		}
		if f.Sync() != nil {
			return diskError
		}
		return nil
	})
	if e := f.Close(); e != nil && err == nil {
		err = diskError
	}
	return h.Sum(nil), err
}

func (a *installer) download(ctx context.Context, root, v string, progress func(int)) error {
	stage := filepath.Join(root, "updates")
	if os.MkdirAll(stage, 0700) != nil {
		return diskError
	}
	work, err := os.MkdirTemp(stage, "desktop-")
	if err != nil {
		return diskError
	}
	_, suffix := releaseTarget()
	a.path = filepath.Join(work, suffix)
	defer func() {
		if a.path == "" {
			os.RemoveAll(work)
		}
	}()
	out, err := os.OpenFile(a.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		a.path = ""
		return diskError
	}
	sum, err := downloadFile(ctx, releases+"/download/v"+v+"/"+a.Name, out, a.Size, progress)
	if err == nil && hex.EncodeToString(sum) != a.SHA256 {
		err = verificationFailed
	}
	if err == nil && runtime.GOOS == "darwin" {
		cmd := exec.CommandContext(ctx, "/usr/sbin/pkgutil", "--check-signature", a.path)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		data, e := cmd.Output()
		signed := false
		for line := range strings.Lines(string(data)) {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "1. Developer ID Installer: ") && strings.HasSuffix(line, " (7XHD3254Y2)") {
				signed = true
			}
		}
		if e != nil || !signed || exec.CommandContext(ctx, "/usr/sbin/spctl", "--assess", "--type", "install", a.path).Run() != nil {
			err = verificationFailed
		}
	}
	if err != nil {
		a.path = ""
	}
	return err
}

func (a installer) discard() {
	if a.path != "" {
		os.Remove(a.path)
		os.Remove(filepath.Dir(a.path))
	}
}

func (a installer) install(resume bool) error {
	if !canUpdate() || !a.verified() {
		return verificationFailed
	}
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/usr/bin/pkexec"); err != nil {
			return errors.New("Install polkit or use the manual Linux installer.")
		}
	}
	helper := "update.sh"
	if runtime.GOOS == "windows" {
		helper = "update.ps1"
	}
	script, err := resources.ReadFile(helper)
	if err != nil {
		return invalidRelease
	}
	cmd := exec.Command("/bin/sh", "-c", string(script), "ratash-update")
	if runtime.GOOS == "windows" {
		cmd = exec.Command(`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, "-NoProfile", "-NonInteractive", "-Command", string(script))
	}
	cmd.Dir = filepath.Dir(a.path)
	restart := "no"
	if resume {
		restart = "yes"
	}
	cmd.Env = append(os.Environ(), "RATASH_UPDATE_PID="+strconv.Itoa(os.Getpid()), "RATASH_UPDATE_NAME="+filepath.Base(a.path), "RATASH_UPDATE_SHA="+a.SHA256, "RATASH_UPDATE_RESUME="+restart)
	background(cmd)
	if cmd.Start() != nil {
		return errors.New("Could not launch the update installer.")
	}
	return cmd.Process.Release()
}

func (d *desktop) checkUpdate(manual bool) {
	if d.client == nil || (d.upgrade.phase != "" && d.upgrade.phase != "staged") {
		return
	}
	// A tray session can span several releases. Keep the verified download
	// available for quit until its replacement has also passed verification.
	previous := d.upgrade
	current := version
	if previous.desktop != nil {
		current = previous.version
	}
	d.upgrade = updater{phase: "checking", desktop: previous.desktop}
	go func() {
		v, pkg, err := check(d.ctx, current)
		var desktop *desktopUpdate
		if pkg != nil {
			d.update(func() { d.upgrade = updater{phase: "downloading", version: v, desktop: previous.desktop} })
			progress := func(n int) { d.update(func() { d.upgrade.progress = n }) }
			if pkg.feed != nil && nativeEnabled() {
				desktop, err = stageDesktop(d.ctx, d.client.root, *pkg.feed, progress)
			} else {
				err = pkg.download(d.ctx, d.client.root, v, progress)
			}
		}
		d.update(func() {
			if previous.desktop != nil {
				if err != nil || pkg == nil {
					d.upgrade = previous
					return
				}
				os.Remove(previous.desktop.file)
			}
			d.upgrade = updater{}
			switch {
			case err != nil:
				if manual {
					d.upgrade.message = err.Error()
				}
			case desktop != nil:
				d.upgrade = updater{phase: "staged", version: v, desktop: desktop}
			case pkg != nil:
				d.upgrade = updater{phase: "ready", version: v, pkg: pkg}
			case manual:
				d.upgrade.message = "Ratash is up to date."
			}
			d.syncTray()
		})
	}()
}

func (d *desktop) canRestart() bool {
	return !d.busy() && (d.upgrade.phase == "staged" ||
		(d.upgrade.phase == "ready" && d.link != "connecting" && d.link != "stale"))
}

func (d *desktop) restartUpdate() {
	if !d.canRestart() {
		return
	}
	if d.upgrade.phase == "staged" {
		mygo.App.Relaunch()
		return
	}
	pkg, resume := d.upgrade.pkg, d.status.online() || d.reconnecting()
	d.upgrade.phase = "installing"
	d.syncTray()
	go func() {
		err := pkg.install(resume)
		if err != nil {
			pkg.discard()
		}
		d.update(func() {
			if err != nil {
				d.upgrade = updater{message: err.Error()}
				d.syncTray()
			} else {
				mygo.App.Quit()
			}
		})
	}()
}
