//go:build darwin || linux

package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

const (
	resourceProbe = "scripts/macos-release-resource-probe.sh"
	metadataPath  = "fixtures/release/benchmark-metadata-v1.json"
)

type machine struct {
	Arch     string `json:"architecture"`
	Hardware string `json:"hardware_model"`
	CPU      string `json:"cpu_model"`
	Count    int    `json:"logical_cpu_count"`
	Memory   int64  `json:"memory_bytes"`
	OS       string `json:"os_version"`
}
type provenance struct {
	Runner    machine `json:"runner_profile"`
	Revision  string  `json:"revision"`
	Compiler  string  `json:"go_version"`
	Source    string  `json:"source_tree_sha256"`
	Modules   string  `json:"go_sum_sha256"`
	Collector string  `json:"collector_sha256"`
	Workload  string  `json:"workload_manifest_sha256"`
	Binary    string  `json:"release_binary_sha256"`
	Fixture   string  `json:"fixture_binary_sha256"`
	Probe     string  `json:"resource_probe_sha256"`
}

func source(w *workload, binary string) (provenance, error) {
	p := provenance{Compiler: runtime.Version(), Workload: digest(w.manifest)}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return p, errors.New("capture requires macOS 15 on Apple Silicon")
	}
	p.Runner.Arch = "aarch64"
	p.Runner.Count = runtime.NumCPU()
	for name, key := range map[*string][]string{&p.Runner.Hardware: {"sysctl", "-n", "hw.model"}, &p.Runner.CPU: {"sysctl", "-n", "machdep.cpu.brand_string"}, &p.Runner.OS: {"sw_vers", "-productVersion"}, &p.Revision: {"git", "rev-parse", "HEAD"}} {
		b, e := exec.Command(key[0], key[1:]...).Output()
		if e != nil {
			return p, e
		}
		*name = strings.TrimSpace(string(b))
	}
	if !strings.HasPrefix(p.Runner.OS, "15.") {
		return p, errors.New("capture requires macOS 15")
	}
	b, e := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if e != nil {
		return p, e
	}
	if p.Runner.Memory, e = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); e != nil {
		return p, e
	}
	b, e = exec.Command("git", "ls-files", "-z").Output()
	if e != nil {
		return p, e
	}
	tree, collector := sha256.New(), sha256.New()
	for name := range bytes.SplitSeq(b, []byte{0}) {
		file := string(name)
		if file == "" || file == metadataPath {
			continue
		}
		data, e := os.ReadFile(file)
		if e != nil {
			return p, e
		}
		hash := digest(data)
		fmt.Fprintf(tree, "%s\x00%s\n", file, hash)
		if strings.HasPrefix(file, "scripts/benchmark/") || file == "scripts/capture-release-benchmarks-macos.sh" {
			fmt.Fprintf(collector, "%s\x00%s\n", file, hash)
		}
	}
	p.Source = fmt.Sprintf("%x", tree.Sum(nil))
	p.Collector = fmt.Sprintf("%x", collector.Sum(nil))
	exe, e := os.Executable()
	if e != nil {
		return p, e
	}
	for target, path := range map[*string]string{&p.Modules: "go.sum", &p.Probe: resourceProbe, &p.Fixture: exe, &p.Binary: binary} {
		if path == "" {
			continue
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return p, e
		}
		*target = digest(data)
	}
	return p, nil
}
