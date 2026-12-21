//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

const samples = 10

var metricKeys = strings.Fields(`wrapper_binary_bytes one_shot_cli_cold_start_ms supervisor_cold_start_ms
privileged_service_cold_start_ms combined_cold_start_ms supervisor_idle_rss_bytes
privileged_service_idle_rss_bytes combined_idle_rss_bytes idle_wakeups_per_second
probe_peak_memory_bytes probe_peak_concurrency probe_first_pass_ms probe_stale_ratio
rule_parse_20000_ms rule_filter_20000_ms rule_single_mutation_20000_ms
telemetry_sustained_cpu_percent telemetry_peak_memory_bytes observer_cold_start_ms
observer_idle_rss_bytes observer_peak_memory_bytes`)

type projection struct {
	Digest string       `json:"sha256"`
	Values measurements `json:"measurements"`
}
type report struct {
	Schema    int          `json:"schema_version"`
	Status    string       `json:"status"`
	Timestamp string       `json:"captured_at"`
	Inputs    provenance   `json:"inputs"`
	Samples   []projection `json:"samples"`
	Medians   measurements `json:"measurements"`
}

func pretty(v any) ([]byte, error) {
	b, e := json.MarshalIndent(v, "", "  ")
	return append(b, '\n'), e
}
func save(path string, v any) error {
	b, e := pretty(v)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	return errors.Join(e, f.Close())
}
func read(path string, v any) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 16<<20+1))
	if e != nil || len(b) > 16<<20 {
		return "", errors.New("invalid benchmark input size")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e = d.Decode(v); e != nil {
		return "", e
	}
	if d.Decode(&struct{}{}) != io.EOF {
		return "", errors.New("unexpected trailing report data")
	}
	return digest(b), nil
}

func validDigest(s string) bool { _, e := hex.DecodeString(s); return len(s) == 64 && e == nil }

func checkValues(m measurements, smoke bool) error {
	count := 0
	for _, key := range metricKeys {
		if smoke && key == "idle_wakeups_per_second" {
			continue
		}
		n, ok := m[key]
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return fmt.Errorf("invalid measurement %s", key)
		}
		count++
	}
	if len(m) != count || m["probe_peak_concurrency"] < 1 || m["probe_peak_concurrency"] > 32 || m["probe_stale_ratio"] != 0 {
		return errors.New("invalid measurement set or Probe Queue bounds")
	}
	return nil
}

func (s sample) check(smoke bool) error {
	if s.Schema != 1 || s.Smoke != smoke || len(s.Curves) != 5 {
		return errors.New("invalid benchmark sample")
	}
	for _, name := range []string{"supervisor", "privileged_service", "combined_background", "telemetry", "observer"} {
		points := s.Curves[name+"_rss_bytes"]
		n := 60
		if name == "telemetry" || name == "observer" {
			n = seconds
		}
		if smoke {
			n = 2
		}
		if len(points) != n+1 {
			return fmt.Errorf("incomplete %s RSS curve", name)
		}
		for i, p := range points {
			offset := p.Milliseconds - int64(i)*1000
			if offset < 0 || offset >= 1000 || p.Bytes <= 0 {
				return fmt.Errorf("invalid %s RSS point %d", name, i)
			}
		}
	}
	for i, p := range s.Curves["combined_background_rss_bytes"] {
		if p.Bytes != s.Curves["supervisor_rss_bytes"][i].Bytes+s.Curves["privileged_service_rss_bytes"][i].Bytes {
			return errors.New("combined RSS does not match the process samples")
		}
	}
	return checkValues(s.Measurements, smoke)
}

func summarize(rows []projection) (measurements, error) {
	if len(rows) != samples {
		return nil, errors.New("ten full samples are required")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.Digest] || !validDigest(row.Digest) {
			return nil, errors.New("invalid or duplicate raw sample")
		}
		seen[row.Digest] = true
		if e := checkValues(row.Values, false); e != nil {
			return nil, e
		}
	}
	m := measurements{}
	for _, key := range metricKeys {
		values := make([]float64, samples)
		for i, row := range rows {
			values[i] = row.Values[key]
		}
		m[key] = median(values)
	}
	return m, nil
}

func capture(w *workload, dir, binary, path string) error {
	source, e := source(w, binary)
	if e != nil {
		return e
	}
	report := report{Schema: 1, Status: "review_required", Timestamp: time.Now().UTC().Format(time.RFC3339), Inputs: source}
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) != samples {
		return errors.New("expected exactly ten samples")
	}
	for i := 1; i <= samples; i++ {
		var s sample
		sum, e := read(filepath.Join(dir, fmt.Sprintf("sample-%02d.json", i)), &s)
		if e != nil {
			return e
		}
		if e = s.check(false); e != nil {
			return e
		}
		if s.Inputs != source {
			return errors.New("sample provenance differs from the current source, inputs or runner")
		}
		report.Samples = append(report.Samples, projection{sum, s.Measurements})
	}
	report.Medians, e = summarize(report.Samples)
	if e != nil {
		return e
	}
	return save(path, report)
}

type limits map[string]*float64
type metadata struct {
	Schema      int    `json:"schema_version"`
	Status      string `json:"status"`
	Environment struct {
		Name      string   `json:"runner"`
		Runner    machine  `json:"runner_profile"`
		Samples   int      `json:"samples"`
		Warmups   int      `json:"warmup_samples"`
		Aggregate string   `json:"summary_statistic"`
		Idle      int      `json:"idle_observation_seconds"`
		Telemetry int      `json:"telemetry_observation_seconds"`
		Observer  int      `json:"observer_observation_seconds"`
		Interval  int      `json:"rss_sample_interval_seconds"`
		Curves    []string `json:"rss_curve_names"`
	} `json:"measurement_environment"`
	Workloads struct {
		Profiles int  `json:"profiles"`
		Nodes    int  `json:"active_nodes"`
		Rules    int  `json:"local_rules"`
		App      bool `json:"application_seam_scale"`
		Logs     bool `json:"sustained_core_logs"`
		Traffic  bool `json:"sustained_traffic_samples"`
		Seconds  int  `json:"telemetry_duration_seconds"`
	} `json:"workloads"`
	Generator struct {
		Name    string
		Version int
		Seed    uint64
	} `json:"workload_generator"`
	Defaults     map[string]int `json:"versioned_defaults"`
	Measurements limits         `json:"measurements"`
	Baselines    limits         `json:"baseline_measurements"`
	Thresholds   limits         `json:"thresholds"`
	Budgets      limits         `json:"regression_budgets_percent"`
	Approval     *struct {
		Report report `json:"reviewed_report"`
		Digest string `json:"reviewed_report_sha256"`
	} `json:"approved_capture"`
}

func validate(path string, w *workload, requireApproved bool) error {
	var m metadata
	if _, e := read(path, &m); e != nil {
		return e
	}
	env, work, g := m.Environment, m.Workloads, m.Generator
	if m.Schema != 1 || g.Name != "ratash-release-workload" || g.Version != 3 || g.Seed != seed ||
		env.Name != "dedicated macOS 15 arm64 release runner" || env.Runner.Arch != "aarch64" ||
		env.Samples != samples || env.Warmups != 2 || env.Aggregate != "median" || env.Idle != 60 ||
		env.Observer != seconds || env.Telemetry != seconds || env.Interval != 1 ||
		!reflect.DeepEqual(env.Curves, strings.Fields("supervisor_rss_bytes privileged_service_rss_bytes combined_background_rss_bytes telemetry_rss_bytes observer_rss_bytes")) ||
		!reflect.DeepEqual(m.Defaults, map[string]int{"core_restart_limit": 3, "core_restart_initial_backoff_ms": 1000, "core_restart_max_backoff_ms": 30000, "core_service_liveness_interval_ms": 5000}) ||
		work.Profiles != profiles || work.Nodes != nodes || work.Rules != rules || work.Seconds != seconds || !work.App || !work.Logs || !work.Traffic {
		return errors.New("release workload or runner metadata changed")
	}
	pending := m.Status == "capture_required"
	if !pending && m.Status != "approved" || pending != (m.Approval == nil) {
		return errors.New("invalid benchmark approval status")
	}
	for _, set := range []limits{m.Measurements, m.Baselines, m.Thresholds, m.Budgets} {
		if len(set) != len(metricKeys) {
			return errors.New("incomplete measurement metadata")
		}
		for _, k := range metricKeys {
			n, ok := set[k]
			if !ok || pending != (n == nil) || n != nil && *n < 0 {
				return fmt.Errorf("invalid metadata value for %s", k)
			}
		}
	}
	if pending {
		if requireApproved {
			return errors.New("the fixed-runner capture still requires approval")
		}
		if env.Runner != (machine{Arch: "aarch64"}) {
			return errors.New("unexpected hardware binding before approval")
		}
		return nil
	}
	r := m.Approval.Report
	b, e := pretty(r)
	if e != nil || digest(b) != m.Approval.Digest || r.Schema != 1 || r.Status != "review_required" || env.Runner != r.Inputs.Runner {
		return errors.New("invalid reviewed report")
	}
	if _, e = time.Parse(time.RFC3339, r.Timestamp); e != nil {
		return e
	}
	current, e := source(w, "")
	if e != nil {
		return e
	}
	if !validDigest(r.Inputs.Binary) || !validDigest(r.Inputs.Fixture) || len(r.Inputs.Revision) != 40 {
		return errors.New("invalid executable provenance")
	}
	// The approval commit changes the revision and the collector may be run
	// from a different path. Bind source content independently of those values.
	current.Revision, current.Binary, current.Fixture = r.Inputs.Revision, r.Inputs.Binary, r.Inputs.Fixture
	if current != r.Inputs {
		return errors.New("the recorded source, compiler, workload or hardware no longer matches")
	}
	medians, e := summarize(r.Samples)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(medians, r.Medians) {
		return errors.New("report medians differ from raw measurements")
	}
	for k, n := range medians {
		if *m.Measurements[k] != n || n > *m.Thresholds[k] || n > *m.Baselines[k]*(1+*m.Budgets[k]/100) {
			return fmt.Errorf("measurement %s differs from its approval or exceeds its budget", k)
		}
	}
	return nil
}
