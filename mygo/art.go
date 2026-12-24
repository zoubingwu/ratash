package main

import (
	"bytes"
	"image/png"
	"io/fs"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var regions = strings.Fields("JP HK SG TW KR TH PH US CA GB AU NZ NL DE FR CH SE FI IT ES AT PL IE NO AE ID MY DK IN VN PT CN MO RU TR")
var cities = []struct{ region, scene, words string }{
	{"JP", "osaka", "osaka|大阪"}, {"JP", "tokyo", "tokyo|東京|东京"},
	{"HK", "hong-kong", "hong kong|hongkong|hong-kong|香港"}, {"SG", "singapore", "singapore|新加坡"},
	{"TW", "taipei", "taipei|台北|臺北"}, {"US", "san-francisco", "san jose|san francisco|旧金山"},
	{"US", "new-york", "new york|纽约"}, {"FR", "paris", "paris|巴黎"}, {"GB", "london", "london|伦敦"},
	{"US", "zurich", "seattle"}, {"CA", "zurich", "vancouver"}, {"CH", "zurich", "zurich|geneva"}, {"NO", "zurich", "oslo"},
	{"AU", "sydney", "sydney|melbourne"}, {"NZ", "sydney", "auckland"}, {"US", "", "los angeles|dallas|chicago|美国"},
	{"CA", "", "toronto"}, {"KR", "", "seoul|首尔|韩国"}, {"JP", "osaka", "japan|nagoya|日本"},
	{"TW", "", "taiwan|台湾|臺湾|台灣|臺灣"}, {"IN", "", "mumbai|delhi"}, {"VN", "", "hanoi"}, {"PT", "", "lisbon"},
	{"TH", "", "bangkok"}, {"PH", "", "manila"}, {"NL", "", "amsterdam"}, {"DE", "", "frankfurt|berlin"},
	{"SE", "", "stockholm"}, {"FI", "", "helsinki"}, {"IT", "", "milan|rome"}, {"ES", "", "madrid"},
	{"PL", "", "warsaw"}, {"AT", "", "vienna"}, {"IE", "", "dublin"}, {"ID", "", "jakarta"}, {"AE", "", "dubai"},
	{"DK", "", "copenhagen"}, {"MY", "", "kuala lumpur"},
}

func splitName(name string) (text, emoji, region string) {
	name = displayName(name)
	s := strings.TrimLeftFunc(name, unicode.IsSpace)
	a, n := utf8.DecodeRuneInString(s)
	b, m := utf8.DecodeRuneInString(s[n:])
	if a >= 0x1f1e6 && a <= 0x1f1ff && b >= 0x1f1e6 && b <= 0x1f1ff {
		text = strings.TrimLeftFunc(s[n+m:], unicode.IsSpace)
		if text == "" {
			text = name
		}
		return text, s[:n+m], string([]byte{byte(a-0x1f1e6) + 'A', byte(b-0x1f1e6) + 'A'})
	}
	return name, "", ""
}

func title(name string) string { t, _, _ := splitName(name); return t }

func city(name string) (region, scene string) {
	letter := func(b byte) bool { return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' }
	word := func(b byte) bool { return letter(b) || b >= '0' && b <= '9' || b == '_' }
	prefix := ""
	if len(name) >= 2 && (len(name) == 2 || !letter(name[2])) {
		prefix = name[:2]
	}
	lower := strings.ToLower(name)
	for _, p := range cities {
		if (p.region == "HK" || p.region == "SG" || p.words == "japan|nagoya|日本") && strings.EqualFold(prefix, p.region) {
			return p.region, p.scene
		}
		for w := range strings.SplitSeq(p.words, "|") {
			i := strings.Index(lower, w)
			if i >= 0 && (w[0] >= 128 || ((i == 0 || !word(lower[i-1])) && (i+len(w) == len(lower) || !word(lower[i+len(w)])))) {
				return p.region, p.scene
			}
		}
	}
	if len(prefix) == 2 && letter(prefix[0]) && letter(prefix[1]) && prefix == strings.ToUpper(prefix) {
		return prefix, ""
	}
	return "", ""
}

type sceneImages struct {
	name         string
	flags, scene *ui.Bitmap
}

type artwork struct {
	sceneImages
	mark              *ui.SVG
	tray              [2][]byte
	want              string
	loading, uploaded bool
}

func asset(name string) []byte { b, _ := fs.ReadFile(resources, "assets/"+name); return b }

func loadArt() artwork {
	var art artwork
	art.mark = ui.MustParseSVG(asset("ratash.svg"))
	for i, name := range []string{"inactive", "active"} {
		icon := ui.MustParseSVG(asset(name + ".svg"))
		var b bytes.Buffer
		_ = png.Encode(&b, icon.Image(40, 40, nil))
		art.tray[i] = b.Bytes()
	}
	return art
}

// Once displayed, keep the uploaded textures and their compressed sources.
func (a *artwork) releasePixels() {
	if a.uploaded || a.flags == nil || a.scene == nil {
		return
	}
	a.flags.ReleasePixels()
	a.scene.ReleasePixels()
	a.uploaded = true
}

func (a *artwork) clear() { a.flags, a.scene, a.want, a.name = nil, nil, "", "" }

func sceneName(n *node, dark bool) string {
	name := "skyline"
	if n != nil {
		if _, s := city(title(n.Name)); s != "" {
			name = s
		}
	}
	if dark {
		name += "-dark"
	}
	return name
}

func decodeScene(name string, flags *ui.Bitmap) sceneImages {
	if flags == nil {
		flags, _ = ui.DecodeBitmap(asset("flags.webp"))
	}
	scene, _ := ui.DecodeBitmap(asset("scenes/" + name + ".webp"))
	return sceneImages{name, flags, scene}
}

func (d *desktop) loadScene() {
	if !d.visible() || d.tab != proxies || d.catalog == nil || d.win == nil {
		return
	}
	name := sceneName(d.picked(), mygo.Theme.IsDark())
	art := &d.art
	art.want = name
	if art.loading || name == art.name {
		return
	}
	art.loading = true
	flags := art.flags
	go func() {
		images := decodeScene(name, flags)
		d.update(func() {
			art.loading = false
			if art.want == "" {
				return
			}
			if name == art.want {
				art.sceneImages, art.uploaded = images, false
			} else {
				art.flags = images.flags
				d.loadScene()
			}
		})
	}()
}

// Each flag is a 90 px tile. Use one texture for every visible row.
func (d *desktop) region(c *ui.Context, name string, group bool, size float32) string {
	t, emoji, code := splitName(name)
	if code == "" {
		code, _ = city(name)
	}
	e := ui.Box(c).Size(size, size).Shrink(0).Radius(size/2).Center().Background(d.palette.surface).Shadow(0, 1, 3, 0, ui.Hex("#1527481c"))
	if !group && d.art.flags != nil {
		for i, r := range regions {
			if code == r {
				src := ui.Rect{X: float32(i%7) * 90, Y: float32(i/7) * 90, W: 90, H: 90}
				e.Draw(func(p *ui.Painter, r ui.Rect) { p.ImageRegion(d.art.flags, src, r, ui.ImageOptions{}) })
				return t
			}
		}
	}
	e.Children(func() {
		if emoji != "" {
			ui.Text(c, emoji).FontSize(19)
		} else if group {
			icon(c, "profiles", 18, d.palette.blue)
		} else {
			icon(c, "nodes", 18, d.palette.blue)
		}
	})
	return t
}
