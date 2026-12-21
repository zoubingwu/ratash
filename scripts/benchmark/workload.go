//go:build darwin || linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/zoubingwu/ratash/internal/mihomo"
)

const (
	profiles             = 100
	nodes                = 10000
	rules                = 20000
	seconds              = 1800
	logsPerSecond        = 4
	seed          uint64 = 5210471535391298131
	manifestName         = "workload-manifest-v1.json"
)

type object = map[string]any

type workload struct {
	data     map[string][]byte
	manifest []byte
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func nodeName(i int) string     { return fmt.Sprintf("Release Node %05d", i) }
func ruleText(i int) string     { return fmt.Sprintf("DOMAIN-SUFFIX,rule-%05d.example.invalid,PROXY", i) }
func traffic(i int) (uint64, uint64) {
	return (uint64(i)*3571 + seed) % 2000000, (uint64(i)*7919 + seed) % 8000000
}
func logLine(i, j int) (string, string) {
	return [...]string{"debug", "info", "warn", "error"}[(i+j)%4], fmt.Sprintf("release telemetry %04d-%02d", i, j)
}
func generator() object { return object{"name": "ratash-release-workload", "version": 3, "seed": seed} }

func generate() (*workload, error) {
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	w := &workload{data: map[string][]byte{}}
	artifacts := object{}
	finish := func(name string, n int) {
		w.data[name] = bytes.Clone(b.Bytes())
		artifacts[name] = object{"bytes": b.Len(), "records": n, "sha256": digest(b.Bytes())}
		b.Reset()
	}
	for i := range profiles {
		if e := encoder.Encode(object{"id": fmt.Sprintf("00000000-0000-4000-8000-%012x", i), "active": i == 0,
			"name": fmt.Sprintf("Release Profile %03d", i), "subscription_url": fmt.Sprintf("https://profile-%03d.example.invalid/subscription", i)}); e != nil {
			return nil, e
		}
	}
	finish("profiles.ndjson", profiles)
	for i := range nodes {
		name := nodeName(i)
		if e := encoder.Encode(object{"id": mihomo.NodeID("core", name), "name": name, "proxy_type": "socks5", "source": "core", "available": true}); e != nil {
			return nil, e
		}
	}
	finish("active-nodes.ndjson", nodes)
	b.WriteString("rules:\n")
	for i := range rules {
		fmt.Fprintf(&b, "- %s\n", ruleText(i))
	}
	finish("rules.yaml", rules+1)
	for i := range seconds {
		up, down := traffic(i)
		if e := encoder.Encode(object{"second": i, "type": "traffic", "upload_bytes_per_second": up, "download_bytes_per_second": down}); e != nil {
			return nil, e
		}
		for j := range logsPerSecond {
			level, message := logLine(i, j)
			if e := encoder.Encode(object{"type": "core_log", "level": level, "message": message, "second": i, "sequence": j}); e != nil {
				return nil, e
			}
		}
	}
	finish("telemetry.ndjson", seconds*(1+logsPerSecond))
	manifest := object{"schema_version": 1, "generator": generator(), "artifacts": artifacts, "scale": object{
		"profiles": profiles, "active_nodes": nodes, "local_rules": rules, "telemetry_duration_seconds": seconds,
		"core_log_records": seconds * logsPerSecond, "traffic_sample_records": seconds}}
	data, e := json.MarshalIndent(manifest, "", "  ")
	w.manifest = append(data, '\n')
	return w, e
}

func (w *workload) save(dir string) error {
	if e := os.Mkdir(dir, 0700); e != nil {
		return e
	}
	for name, data := range w.data {
		if e := os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
			return e
		}
	}
	return os.WriteFile(filepath.Join(dir, manifestName), w.manifest, 0600)
}

func (w *workload) verify(path string) error {
	verify := func(file string, expected []byte) error {
		info, e := os.Lstat(file)
		if e != nil || !info.Mode().IsRegular() || info.Size() != int64(len(expected)) {
			return fmt.Errorf("invalid workload file %s", file)
		}
		b, e := os.ReadFile(file)
		if e != nil || !bytes.Equal(b, expected) {
			return errors.New("workload differs from the pinned generator")
		}
		return nil
	}
	if e := verify(path, w.manifest); e != nil {
		return e
	}
	for name, b := range w.data {
		if e := verify(filepath.Join(filepath.Dir(path), name), b); e != nil {
			return e
		}
	}
	return nil
}
