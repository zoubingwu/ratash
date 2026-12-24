package state

import (
	"net/http"
	"net/url"
	"testing"
)

func TestSubscriptionPrivacy(t *testing.T) {
	const raw = "https://user:password@example.test/key7?private=value"
	if Redact(raw) != "https://example.test" || Name(raw, "123456789", "key7") != "example.test-12345678" {
		t.Fatal("subscription credentials in a display field")
	}
	first, _ := url.Parse("http://example.test")
	secure, _ := url.Parse(raw)
	via := []*http.Request{{URL: first}, {URL: secure}}
	if download.CheckRedirect(&http.Request{URL: first}, via) == nil {
		t.Fatal("accepted HTTPS downgrade after an HTTP start")
	}
}
