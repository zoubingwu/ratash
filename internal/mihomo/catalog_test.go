package mihomo

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPinnedProxyProjection(t *testing.T) {
	if NodeID("provider", "provider-a", "HK 01") != "node_v1_d3b2ca5c2b88ec6ac504239555f7ce0baa5033606a73a3fb41a4444e1f9c94ee" {
		t.Fatal("V1 saved selection cannot be restored")
	}
	var p proxies
	var ext providers
	for file, v := range map[string]any{"proxies": &p, "providers": &ext} {
		b, e := os.ReadFile("../../fixtures/mihomo/v1.19.28/" + file + ".json")
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(b, v); e != nil {
			t.Fatal(e)
		}
	}
	view, e := project(p, ext, []string{"Manual", "Automatic"}, 7, nil)
	if e != nil {
		t.Fatal(e)
	}
	if view.Primary == nil || view.Primary.Name != "Manual" || view.Primary.Selected == nil || view.Primary.Selected.ID != NodeID("provider", "alpha", "provider-only") {
		t.Fatal(view.Primary)
	}
	if target := view.URLTests["Automatic"]; target.Name != "core-a" || target.ID != NodeID("core", "core-a") {
		t.Fatal("unexpected URLTest target", target)
	}
	if n, ids := view.Primary.Resolve("shared"); n.ID != nil || len(ids) != 2 {
		t.Fatal(n, ids)
	}
	if n, _ := view.Primary.Resolve("missing"); n.ID != nil {
		t.Fatal(n)
	}
}
