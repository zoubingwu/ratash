package config

import (
	"bytes"
	"reflect"
	"slices"

	"github.com/zoubingwu/ratash/internal/state"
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

func MatchesState(st *state.State, snapshot func(*state.Profile) ([]byte, error), raw []byte) bool {
	if st.LocalID == "" {
		return MatchesSaved(raw, st.Rules, st.Config)
	}
	actual, err := parse(st.Config)
	if err != nil {
		return false
	}
	ep := Endpoint{Path: value(actual, controllerField()), Secret: value(actual, "secret")}
	c, err := Committed(st, snapshot, ep)
	return err == nil && c.Mode == st.Mode && slices.Equal(c.Rules, st.Rules)
}

// Committed accepts an exact previous compilation for startup and live
// handoff. A new Runtime Generation always uses Compose's current defaults.
func Committed(st *state.State, snapshot func(*state.Profile) ([]byte, error), ep Endpoint) (*Config, error) {
	c, err := Compose(st, snapshot, ep)
	if err == nil && !bytes.Equal(c.YAML, st.Config) {
		c, err = compose(st, snapshot, ep, true)
	}
	if err != nil || !bytes.Equal(c.YAML, st.Config) {
		return nil, ErrInvalid
	}
	return c, nil
}
