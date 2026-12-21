package config

import (
	"bytes"
	"reflect"
)

// MatchesSaved checks the committed Effective Configuration against the
// Profile Snapshot and Local Rule Set before the Supervisor rebinds the Core.
// The result only authorizes a fresh compilation. No saved bytes are launched.
func MatchesSaved(raw []byte, rules []string, saved []byte) bool {
	actual, err := parse(saved)
	if err != nil {
		return false
	}
	ep := Endpoint{Path: value(actual, controllerField()), Secret: value(actual, "secret")}
	cfg, err := Compile(raw, rules, ep)
	if err != nil {
		return false
	}
	if bytes.Equal(cfg.YAML, saved) {
		return true
	}

	// Earlier V1 releases used a different YAML serializer. Compare the
	// decoded, fully typed document, including all Core-owned fields.
	expected, err := parse(cfg.YAML)
	if err != nil {
		return false
	}
	matches := func() bool { return reflect.DeepEqual(actual, expected) }
	if matches() {
		return true
	}
	profile, err := parse(raw)
	if err != nil {
		return false
	}
	restore := func(dst, src doc, keys ...string) {
		for _, key := range keys {
			if v, ok := src[key]; ok {
				dst[key] = v
			} else {
				delete(dst, key)
			}
		}
	}
	// Policy v6 retained the Profile's Geo URLs.
	restore(expected, profile, "geox-url")
	if matches() {
		return true
	}
	// Policy v5 disabled the top-level sniffer destination override.
	expected["sniffer"].(doc)["override-destination"] = false
	if matches() {
		return true
	}
	// Policy v4 managed DNS enablement and fallback, leaving the other
	// domain recovery fields and sniffer with the Profile.
	restore(expected, profile, "ipv6", "sniffer")
	dns, _ := profile["dns"].(doc)
	restore(expected["dns"].(doc), dns, "ipv6", "enhanced-mode", "fake-ip-range", "fake-ip-range6", "fake-ip-filter-mode", "fake-ip-filter")
	if matches() {
		return true
	}
	// Policy v3 accepted a boolean Profile setting for automatic updates.
	if v, present := profile["geo-auto-update"]; present {
		if _, ok := v.(bool); !ok {
			return false
		}
	}
	restore(expected, profile, "geo-auto-update")
	return matches()
}
