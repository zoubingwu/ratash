package mihomo

import (
	"strings"
	"testing"
)

func TestConnectionFrameLimit(t *testing.T) {
	frame := `{"connections":[{"id":"one","metadata":{"host":"one.test"},"chains":["DIRECT"]},` +
		`{"chains":["Manual"]},` + strings.Repeat(`{},`, MaxConnections-2) + `{"id":"extra"}],"downloadTotal":42}`
	got, err := DecodeConnections([]byte(frame))
	if err != nil || got.Count != MaxConnections+1 || len(got.Rows) != MaxConnections || got.DownloadTotal != 42 {
		t.Fatal("invalid projection or totals", err)
	}
	if got.Rows[0].Chains[0] != "DIRECT" || got.Rows[1].Chains[0] != "Manual" || got.Rows[1].Host != nil || got.Rows[1].ID != "" {
		t.Fatal("connection data leaked between rows")
	}
}
