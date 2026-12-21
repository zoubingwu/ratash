package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	pinned "github.com/zoubingwu/ratash/fixtures/mihomo/v1.19.28"
	"github.com/zoubingwu/ratash/internal/config"
)

// The shared index and snapshot directory names are compatible with V1.
// Only the service fetches assets. A manual check never touches a live Core.
type geoIndex struct {
	Current  *string  `json:"current"`
	Previous *string  `json:"previous"`
	Checked  [4]int64 `json:"checked"`
}
type geoCatalog struct {
	Assets []asset `json:"assets"`
}
type needs struct {
	Country bool `json:"country"`
	GeoIP   bool `json:"dat"`
	Site    bool `json:"site"`
	ASN     bool `json:"asn"`
}

func required(n config.Needs) needs { return needs{n.Country, n.GeoIP, n.Site, n.ASN} }
func (n needs) includes(name string) bool {
	switch name {
	case "ASN.mmdb":
		return n.ASN
	case "GeoIP.dat":
		return n.GeoIP
	case "Country.mmdb":
		return n.Country
	case "GeoSite.dat":
		return n.Site
	}
	return false
}

type selection struct {
	ID    *string `json:"id"`
	Needs needs   `json:"needs"`
}
type geoStore struct{ root, cache string }
type snapshot struct {
	dir string
	geoCatalog
}

var bundled = sync.OnceValue(func() geoCatalog {
	var catalog geoCatalog
	if json.Unmarshal(pinned.GeoData, &catalog) != nil || len(catalog.Assets) != 4 {
		panic("invalid Geo data manifest")
	}
	return catalog
})
var remoteFiles = [4]string{"GeoLite2-ASN.mmdb", "country.mmdb", "geoip.dat", "geosite.dat"}

func (s geoStore) index() (idx geoIndex) {
	if readJSON(filepath.Join(s.cache, "index.json"), &idx) != nil {
		return geoIndex{}
	}
	return idx
}
func (s geoStore) active() (sel selection) {
	if readJSON(filepath.Join(s.cache, "active.json"), &sel) != nil {
		return selection{}
	}
	return sel
}
func (s geoStore) mark(sel selection) error {
	return publishJSON(filepath.Join(s.cache, "active.json"), sel)
}
func (s geoStore) available() []string {
	idx := s.index()
	choices := make([]string, 0, 4)
	for _, id := range []*string{idx.Current, idx.Previous, s.active().ID} {
		if id != nil && validID(*id) && !slices.Contains(choices, *id) {
			choices = append(choices, *id)
		}
	}
	return append(choices, "")
}
func validID(id string) bool { u, err := uuid.Parse(id); return err == nil && u.String() == id }
func (s geoStore) load(id string) (snapshot, error) {
	if requireDirectory(s.root) != nil {
		return snapshot{}, ErrGeo
	}
	if id == "" {
		var cat geoCatalog
		for _, a := range bundled().Assets {
			if required(config.Offline).includes(a.Name) {
				cat.Assets = append(cat.Assets, a)
			}
		}
		return snapshot{s.root, cat}, nil
	}
	if !validID(id) || requireDirectory(s.cache) != nil {
		return snapshot{}, ErrGeo
	}
	dir := filepath.Join(s.cache, id)
	var cat geoCatalog
	if requireDirectory(dir) != nil || readJSON(filepath.Join(dir, "assets.json"), &cat) != nil || len(cat.Assets) < 2 || len(cat.Assets) > 4 {
		return snapshot{}, ErrGeo
	}
	for i, a := range cat.Assets {
		if a.Size < 1 || a.Size > maxGeo || !validDigest(a.SHA) || !slices.ContainsFunc(bundled().Assets, func(b asset) bool { return b.Name == a.Name }) || i > 0 && cat.Assets[i-1].Name >= a.Name {
			return snapshot{}, ErrGeo
		}
	}
	if !cat.covers(needs{}) {
		return snapshot{}, ErrGeo
	}
	return snapshot{dir, cat}, nil
}
func (cat geoCatalog) find(name string) (asset, bool) {
	for _, a := range cat.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return asset{}, false
}
func (cat geoCatalog) covers(n needs) bool {
	n.Country, n.Site = true, true
	for _, a := range bundled().Assets {
		if _, ok := cat.find(a.Name); !ok && n.includes(a.Name) {
			return false
		}
	}
	return true
}
func (s geoStore) candidates(n needs) []string {
	var ids []string
	for _, id := range s.available() {
		if snap, e := s.load(id); e == nil && snap.covers(n) {
			ids = append(ids, id)
		}
	}
	return ids
}
func (s geoStore) stage(dir, id string, n needs) ([]asset, error) {
	if !slices.Contains(s.available(), id) {
		return nil, ErrGeo
	}
	snap, e := s.load(id)
	if e != nil || !snap.covers(n) {
		return nil, ErrGeo
	}
	n.Country, n.Site = true, true
	var files []asset
	for _, a := range snap.Assets {
		if n.includes(a.Name) {
			if e = stageAsset(snap.dir, dir, a, 0600); e != nil {
				return nil, ErrGeo
			}
			files = append(files, a)
		}
	}
	return files, nil
}

type geoRequest struct {
	needs  needs
	manual bool
	reply  chan geoResult
}
type geoResult struct {
	changed bool
	err     error
}
type geoWorker struct {
	geoStore
	queue chan geoRequest
}

func (w *geoWorker) check(ctx context.Context, n needs, manual bool) (bool, error) {
	ready := !manual && len(w.candidates(n)) > 0
	if !manual && n == (needs{}) {
		return false, nil
	}
	r := geoRequest{n, manual, make(chan geoResult, 1)}
	select {
	case w.queue <- r:
	default:
		if ready {
			return false, nil
		}
		return false, ErrGeo
	}
	if ready {
		return false, nil
	}
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case v := <-r.reply:
		return v.changed, v.err
	}
}
func (w *geoWorker) run(ctx context.Context) {
	timer := time.NewTicker(time.Hour)
	defer timer.Stop()
	var failedAt time.Time
	var failed needs
	for {
		var req geoRequest
		select {
		case <-ctx.Done():
			return
		case req = <-w.queue:
		case <-timer.C:
		}
		n := req.needs
		if req.manual || req.reply == nil {
			n = w.active().Needs
		}
		var result geoResult
		if n != (needs{}) && (req.manual || n != failed || time.Since(failedAt) >= time.Hour || len(w.candidates(n)) == 0) {
			run, cancel := context.WithTimeout(ctx, 32*time.Second)
			result.changed, result.err = w.refresh(run, n, req.manual)
			cancel()
			if result.err != nil {
				failed, failedAt = n, time.Now()
			} else {
				failed = needs{}
			}
		}
		if req.reply != nil {
			req.reply <- result
		}
	}
}

func (s geoStore) refresh(ctx context.Context, n needs, manual bool) (bool, error) {
	index := s.index()
	id := ""
	if index.Current != nil {
		id = *index.Current
	}
	old, e := s.load(id)
	if e != nil {
		old, e = s.load("")
		if e != nil {
			return false, e
		}
	}
	fresh := uuid.NewString()
	dir := filepath.Join(s.cache, fresh)
	created := false
	makeDir := func() error {
		if created {
			return nil
		}
		if e := os.Mkdir(dir, 0755); e != nil {
			return e
		}
		created = true
		return os.Chmod(dir, 0755)
	}
	defer func() {
		if created {
			os.RemoveAll(dir)
		}
	}()
	var cat geoCatalog
	first := !old.covers(n)
	now := time.Now().Unix()
	for i, pin := range bundled().Assets {
		a, ok := old.find(pin.Name)
		checked := index.Checked[i]
		due := checked <= 0 || checked > now || now-checked >= 86400
		if n.includes(pin.Name) && (manual || !ok || !first && due) {
			if !ok && !manual && verifyFile(s.root, pin) == nil {
				if e = makeDir(); e != nil {
					return false, e
				}
				if e = stageAsset(s.root, dir, pin, 0644); e != nil {
					return false, e
				}
				cat.Assets = append(cat.Assets, pin)
				continue
			}
			sum, e := checksum(ctx, remoteFiles[i])
			if e != nil {
				return false, e
			}
			index.Checked[i] = now
			if !ok || a.SHA != sum || verifyFile(old.dir, a) != nil {
				if e = makeDir(); e != nil {
					return false, e
				}
				incoming, e := download(ctx, dir, pin.Name, remoteFiles[i], sum)
				if e != nil {
					return false, e
				}
				cat.Assets = append(cat.Assets, incoming)
				continue
			}
		}
		if ok {
			cat.Assets = append(cat.Assets, a)
		}
	}
	changed := created
	if created {
		for _, a := range cat.Assets {
			if _, e = os.Lstat(filepath.Join(dir, a.Name)); os.IsNotExist(e) {
				if e = stageAsset(old.dir, dir, a, 0644); e != nil {
					return false, e
				}
			} else if e != nil {
				return false, e
			}
		}
		if e = publishJSON(filepath.Join(dir, "assets.json"), cat); e != nil {
			return false, e
		}
		index.Previous, index.Current = index.Current, &fresh
		// A directory sync may fail after the pointer has already changed.
		created = false
	}
	if changed || index.Checked != s.index().Checked {
		if e = publishJSON(filepath.Join(s.cache, "index.json"), index); e != nil {
			return false, e
		}
		s.prune()
	}
	return changed, nil
}
func (s geoStore) prune() {
	var idx geoIndex
	if readJSON(filepath.Join(s.cache, "index.json"), &idx) != nil {
		return
	}
	keep := s.available()
	entries, _ := os.ReadDir(s.cache)
	for _, entry := range entries {
		id := entry.Name()
		if entry.IsDir() && validID(id) && !slices.Contains(keep, id) {
			os.RemoveAll(filepath.Join(s.cache, id))
		}
	}
}

var geoHTTP = &http.Client{
	Timeout:   24 * time.Second,
	Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 6 * time.Second}).DialContext, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		u := req.URL
		if len(via) > 2 || u.Scheme != "https" || u.User != nil || (u.Host != "release-assets.githubusercontent.com" && u.Host != "objects.githubusercontent.com") {
			return ErrGeo
		}
		return nil
	},
}

func fetch(ctx context.Context, name string, w io.Writer, limit int64) error {
	const base = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/"
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, base+name, nil)
	if e != nil {
		return ErrGeo
	}
	req.Header.Set("User-Agent", "Ratash")
	resp, e := geoHTTP.Do(req)
	if e != nil {
		return ErrGeo
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return ErrGeo
	}
	count, e := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if e != nil || count == 0 || count > limit {
		return ErrGeo
	}
	return nil
}
func checksum(ctx context.Context, name string) (string, error) {
	var b bytes.Buffer
	if e := fetch(ctx, name+".sha256sum", &b, 256); e != nil {
		return "", e
	}
	fields := strings.Fields(b.String())
	if len(fields) != 2 || fields[1] != name || !validDigest(fields[0]) {
		return "", ErrGeo
	}
	return fields[0], nil
}
func download(ctx context.Context, dir, name, remote, sum string) (asset, error) {
	path := filepath.Join(dir, name)
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if e != nil {
		return asset{}, e
	}
	e = fetch(ctx, remote, f, maxGeo)
	if e == nil {
		e = f.Chmod(0644)
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return asset{}, e
	}
	a, e := identify(path, maxGeo)
	if e != nil || a.SHA != sum {
		return asset{}, ErrGeo
	}
	return a, nil
}
