package loghistory

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestArchiveAcrossRestart(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	yesterday := now.AddDate(0, 0, -1)
	s := Open(root)
	s.Append(Record{yesterday.UnixMilli(), "error", "core_api", "[TCP] chatgpt.com:443 using 日本节点 error: DNS lookup timeout"})
	s.Append(Record{now.UnixMilli(), "debug", "core_api", "excluded"})
	s.Append(Record{now.UnixMilli(), "info", "stdout", "GET https://user:private@example.org/sub/key?auth=private\nAuthorization: Bearer private"})
	for i := range 301 {
		s.Append(Record{now.UnixMilli(), "error", "core_api", fmt.Sprintf("chatgpt.com connection refused %d", i)})
	}
	s.Close()
	gz := filepath.Join(root, "logs", yesterday.Format(time.DateOnly)+".log.gz")
	path := filepath.Join(root, "logs", now.Format(time.DateOnly)+".log")
	for _, name := range []string{path, gz} {
		info, err := os.Stat(name)
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatalf("private archive: %v %v", info, err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.Count(string(b), "\n") != 302 || strings.Contains(string(b), "private") || strings.Contains(string(b), "sub/key") || strings.Contains(string(b), "excluded") {
		t.Fatal("unexpected archive contents", err)
	}
	s = Open(root)
	defer s.Close()
	status, err := s.Read(t.Context(), "log_status", Query{})
	if err != nil || status.Gap || status.Earliest != yesterday.UnixMilli() || status.Latest != now.UnixMilli() {
		t.Fatal(status, err)
	}
	q := Query{Since: yesterday.UnixMilli(), Until: now.UnixMilli() + 1, Level: "error", Filter: "chatgpt.com", Limit: 256}
	page, err := s.Read(t.Context(), "log_history", q)
	if err != nil || page.Gap || !page.Truncated || *page.Next != 256 || len(*page.Records) != 256 || (*page.Records)[0].Time != q.Since {
		t.Fatal(page, err)
	}
	q.Offset = *page.Next
	page, err = s.Read(t.Context(), "log_history", q)
	if err != nil || page.Truncated || len(*page.Records) != 46 || (*page.Records)[0].Message != "chatgpt.com connection refused 255" {
		t.Fatal(page, err)
	}
	summary, err := s.Read(t.Context(), "log_stats", q)
	st := summary.Stats
	if err != nil || st.Levels["error"] != 302 || st.Failures != 302 || st.Timeouts != 1 || st.DNS != 1 || st.Domains[0].Count != 302 || st.Nodes[0].Value != "日本节点" {
		t.Fatal(st, err)
	}
	if err := os.Truncate(gz, 12); err != nil {
		t.Fatal(err)
	}
	page, err = s.Read(t.Context(), "log_history", q)
	if err != nil || !slices.Contains(page.Reasons, "read_error") {
		t.Fatal(page, err)
	}
	if _, err = s.Configure(map[string]any{"days": 1, "enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(gz); !os.IsNotExist(err) {
		t.Fatal("expired archive retained")
	}
	s.Append(Record{now.UnixMilli(), "error", "stderr", "disabled"})
	q.Offset = 0
	q.Filter = "disabled"
	page, err = s.Read(t.Context(), "log_history", q)
	if err != nil || !page.Gap || len(*page.Records) != 0 {
		t.Fatal(page, err)
	}
	if err = s.Clear(); err != nil {
		t.Fatal(err)
	}
	status, err = s.Read(t.Context(), "log_status", Query{})
	if err != nil || status.Enabled || status.Bytes != 0 || status.Earliest != 0 {
		t.Fatal(status, err)
	}
}

func TestPriorityLossAndCapacity(t *testing.T) {
	root := t.TempDir()
	now := time.Now().UnixMilli()
	s := Open(root)
	if _, err := s.Configure(map[string]any{"minimum": "debug", "max_mb": 1}); err != nil {
		t.Fatal(err)
	}
	// Hold the writer while producers fill the queue. Enqueue must not block.
	s.disk.Lock()
	for range 600 {
		s.Append(Record{now, "debug", "core_api", "debug"})
	}
	s.Append(Record{now, "error", "stderr", "retained"})
	s.disk.Unlock()
	s.Close()
	s = Open(root)
	defer s.Close()
	q := Query{Since: now, Until: now + 1, Level: "error", Limit: 10}
	result, err := s.Read(t.Context(), "log_history", q)
	if err != nil || result.Dropped != 88 || !slices.Contains(result.Reasons, "record_loss") || len(*result.Records) != 1 || result.Minimum != "debug" {
		t.Fatal(result, err)
	}
	for range 20 {
		s.Append(Record{now, "info", "core_api", strings.Repeat("x", 60000)})
	}
	s.Append(Record{now, "error", "stderr", "latest"})
	result, err = s.Read(t.Context(), "log_history", q)
	if err != nil || result.Bytes > 1<<20 || len(*result.Records) != 1 || (*result.Records)[0].Message != "latest" {
		t.Fatal(result, err)
	}
}

func TestUnavailableArchive(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "logs"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	s := Open(root)
	defer s.Close()
	s.Append(Record{time.Now().UnixMilli(), "error", "stderr", "unavailable"})
	status, err := s.Read(t.Context(), "log_status", Query{})
	if err != nil || status.Dropped != 1 || status.Errors == 0 || !slices.Contains(status.Reasons, "storage_unavailable") {
		t.Fatal(status, err)
	}
}

func TestRedact(t *testing.T) {
	for _, line := range []string{
		"https://u:private@host.invalid/private?q=private",
		"url=ss://private@host.invalid", "token=private", "X-API-Key: private", "Cookie: session=private",
		"Authorization: Basic private", "Bearer private", "user:private@example.org", "GET /path?x=private",
		`{"password":"private"}`, "api_token: private", "subscription_url=private", `msg="{\"token\":\"private\"}"`, `https:\/\/host.example\/private`,
	} {
		if got := redact(line); strings.Contains(got, "private") {
			t.Errorf("secret retained in %q", got)
		}
	}
}
