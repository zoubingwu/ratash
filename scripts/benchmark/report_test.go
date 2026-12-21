//go:build darwin || linux

package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestV1Workload(t *testing.T) {
	w, e := generate()
	if e != nil {
		t.Fatal(e)
	}
	// The previous release generator wrote this exact manifest, including
	// record counts, byte sizes and SHA-256 digests for all four artifacts.
	if digest(w.manifest) != "9f4442a01764df91a9e8f57e1d69be81449c82d77ac47c44ef48a2e94d0f8de0" {
		t.Fatal("the pinned V1 release workload changed")
	}
	if e = validate(filepath.Join("../..", metadataPath), w, false); e != nil {
		t.Fatal(e)
	}
}

func TestReviewRejectsIncompleteEvidence(t *testing.T) {
	rows := make([]projection, samples)
	for i := range rows {
		values := measurements{}
		for _, k := range metricKeys {
			values[k] = 1
		}
		values["probe_stale_ratio"] = 0
		values["observer_idle_rss_bytes"] = float64(i)
		rows[i] = projection{fmt.Sprintf("%064x", i), values}
	}
	m, e := summarize(rows)
	if e != nil || m["observer_idle_rss_bytes"] != 4.5 {
		t.Fatal("invalid median", e)
	}
	if _, e = summarize(append(rows[:9:9], rows[0])); e == nil {
		t.Fatal("accepted a duplicate sample")
	}
	delete(rows[1].Values, "idle_wakeups_per_second")
	if _, e = summarize(rows); e == nil {
		t.Fatal("accepted incomplete measurements")
	}
}
