//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/ipc"
	"go.yaml.in/yaml/v3"
)

type measurements map[string]float64
type point struct {
	Milliseconds int64   `json:"elapsed_ms"`
	Bytes        float64 `json:"rss_bytes"`
}
type sample struct {
	Schema       int                `json:"schema_version"`
	Smoke        bool               `json:"smoke"`
	Inputs       provenance         `json:"inputs"`
	Measurements measurements       `json:"measurements"`
	Curves       map[string][]point `json:"curves"`
}

func median(ns []float64) float64 {
	ns = slices.Clone(ns)
	slices.Sort(ns)
	return (ns[len(ns)/2] + ns[(len(ns)-1)/2]) / 2
}

func (s *sample) benchmarkRules(w *workload) error {
	start := time.Now()
	var doc struct{ Rules []string }
	if e := yaml.Unmarshal(w.data["rules.yaml"], &doc); e != nil {
		return e
	}
	parsed := make([]config.Rule, len(doc.Rules))
	for i, r := range doc.Rules {
		row, e := config.ParseRule(i, r)
		if e != nil {
			return e
		}
		parsed[i] = row
	}
	s.Measurements["rule_parse_20000_ms"] = elapsed(start)
	start = time.Now()
	needle := ruleText(rules - 1)
	n := 0
	for _, r := range parsed {
		if strings.Contains(r.Text, needle) {
			n++
		}
	}
	if n != 1 || len(parsed) != rules {
		return errors.New("invalid rule selection")
	}
	s.Measurements["rule_filter_20000_ms"] = elapsed(start)
	return nil
}

// Each pass samples two processes on the same clock. A smoke run leaves the
// privileged powermetrics measurement absent and is never eligible for review.
func (s *sample) observe(parent context.Context, background bool, one, two int) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	duration := seconds
	name1, name2 := "telemetry", "observer"
	metric := "telemetry_sustained_cpu_percent"
	if background {
		duration = 60
		name1, name2 = "supervisor", "privileged_service"
		metric = "idle_wakeups_per_second"
	}
	if s.Smoke {
		duration = 2
	}
	args := []string{"cpu", strconv.Itoa(one), strconv.Itoa(duration)}
	if background {
		args = []string{"wakeups", strconv.Itoa(duration), strconv.Itoa(one), strconv.Itoa(two)}
	}
	var probe sync.WaitGroup
	var metricValue float64
	var metricErr error
	if !s.Smoke || !background {
		probe.Go(func() {
			if s.Smoke {
				metricValue, metricErr = value(ctx, "/bin/ps", "-o", "%cpu=", "-p", strconv.Itoa(one))
				return
			}
			metricValue, metricErr = value(ctx, resourceProbe, args...)
		})
		defer func() { cancel(); probe.Wait() }()
	}
	var a, b, sum []float64
	start := time.Now()
	record := func(name string, n float64) {
		key := name + "_rss_bytes"
		s.Curves[key] = append(s.Curves[key], point{time.Since(start).Milliseconds(), n})
	}
	for i := 0; i <= duration; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(start.Add(time.Duration(i) * time.Second))):
		}
		x, e := rss(ctx, one)
		if e != nil {
			return e
		}
		y, e := rss(ctx, two)
		if e != nil {
			return e
		}
		record(name1, x)
		record(name2, y)
		a = append(a, x)
		b = append(b, y)
		if background {
			record("combined_background", x+y)
			sum = append(sum, x+y)
		}
	}
	if !s.Smoke || !background {
		probe.Wait()
		if metricErr != nil {
			return fmt.Errorf("%s: %w", metric, metricErr)
		}
		s.Measurements[metric] = metricValue
	}
	if background {
		s.Measurements["supervisor_idle_rss_bytes"] = median(a)
		s.Measurements["privileged_service_idle_rss_bytes"] = median(b)
		s.Measurements["combined_idle_rss_bytes"] = median(sum)
	} else {
		s.Measurements["telemetry_peak_memory_bytes"] = slices.Max(a)
		s.Measurements["observer_peak_memory_bytes"] = slices.Max(b)
		s.Measurements["observer_idle_rss_bytes"] = median(b)
	}
	return nil
}

func collect(parent context.Context, binary string, w *workload, smoke bool) (s sample, err error) {
	ctx, cancel := context.WithTimeout(parent, time.Hour)
	defer cancel()
	env, err := makeSession(binary)
	if err != nil {
		return s, err
	}
	defer os.RemoveAll(env.root)
	s = sample{Schema: 1, Smoke: smoke, Measurements: measurements{}, Curves: map[string][]point{}}
	if !smoke {
		s.Inputs, err = source(w, binary)
		if err != nil {
			return s, err
		}
	}
	m := s.Measurements
	info, e := os.Stat(binary)
	if e != nil {
		return s, e
	}
	m["wrapper_binary_bytes"] = float64(info.Size())
	start := time.Now()
	if e = env.command(ctx, env.binary, "--version").Run(); e != nil {
		return s, e
	}
	m["one_shot_cli_cold_start_ms"] = elapsed(start)
	if e = s.benchmarkRules(w); e != nil {
		return s, e
	}
	f, subscriptions, e := fixtures(ctx, env.root, w)
	if e != nil {
		return s, e
	}
	defer subscriptions.Close()
	combined := time.Now()
	service, e := env.start(ctx, "service")
	if e != nil {
		return s, e
	}
	defer func() { err = errors.Join(err, service.close()) }()
	m["privileged_service_cold_start_ms"] = elapsed(combined)
	start = time.Now()
	supervisor, e := env.start(ctx, "supervisor")
	if e != nil {
		return s, e
	}
	defer func() { err = errors.Join(err, supervisor.close()) }()
	m["supervisor_cold_start_ms"] = elapsed(start)
	m["combined_cold_start_ms"] = elapsed(combined)
	pid := supervisor.cmd.Process.Pid
	if e = s.observe(ctx, true, pid, service.cmd.Process.Pid); e != nil {
		return s, e
	}
	if e = env.load(ctx, f, subscriptions.URL, pid, m); e != nil {
		return s, e
	}
	start = time.Now()
	observer, e := env.start(ctx, "observer")
	if e != nil {
		return s, e
	}
	defer func() { err = errors.Join(err, observer.close()) }()
	m["observer_cold_start_ms"] = elapsed(start)
	if e = s.observe(ctx, false, pid, observer.cmd.Process.Pid); e != nil {
		return s, e
	}
	state, e := env.run(ctx, "status")
	if e != nil {
		return s, e
	}
	for _, k := range []string{"logs", "traffic", "connections"} {
		if state.Data.Streams[k] != "healthy" {
			return s, fmt.Errorf("fixture stream %s did not stay healthy", k)
		}
	}
	tail, e := ipc.Call(ctx, filepath.Join(env.root, "supervisor.sock"), "log_tail", nil)
	if e != nil {
		return s, e
	}
	rows, _ := tail["data"].(object)
	records, _ := rows["records"].([]any)
	if len(records) == 0 || len(records) > 256 {
		return s, errors.New("invalid Core Log tail")
	}
	return s, nil
}
