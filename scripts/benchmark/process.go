//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type session struct {
	root, binary string
}
type worker struct {
	cmd  *exec.Cmd
	pipe io.WriteCloser
	done chan error
}

func (s session) command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = s.root
	cmd.Env = append(os.Environ(), "RATASH_STATE_DIR="+s.root)
	return cmd
}

// EOF shuts a worker down even if the collector disappears. A wedged worker
// cannot hold a failed capture open indefinitely.
func (w *worker) close() error {
	_ = w.pipe.Close()
	select {
	case err := <-w.done:
		return err
	case <-time.After(10 * time.Second):
		_ = w.cmd.Process.Kill()
		<-w.done
		return errors.New("fixture worker did not exit cleanly")
	}
}
func (s session) start(ctx context.Context, role string) (*worker, error) {
	exe, e := os.Executable()
	if e != nil {
		return nil, e
	}
	cmd := s.command(ctx, exe, "fixture", role)
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	cmd.Stderr = os.Stderr
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	w := &worker{cmd, in, make(chan error, 1)}
	ready := make(chan bool, 1)
	go func() {
		line, err := bufio.NewReader(io.LimitReader(out, 128)).ReadString('\n')
		ready <- err == nil && strings.TrimSpace(line) != ""
		w.done <- cmd.Wait()
	}()
	select {
	case ok := <-ready:
		if ok {
			return w, nil
		}
	case <-time.After(30 * time.Second):
	case <-ctx.Done():
	}
	_ = w.close()
	return nil, fmt.Errorf("%s fixture failed to start", role)
}

type result struct {
	Data struct {
		Preflight string            `json:"preflight_id"`
		Profiles  []json.RawMessage `json:"profiles"`
		Rules     []json.RawMessage `json:"rules"`
		Nodes     []json.RawMessage `json:"nodes"`
		Queue     struct {
			Count int      `json:"active_node_count"`
			Stale *float64 `json:"stale_ratio"`
		} `json:"probe_queue"`
		Streams map[string]string `json:"stream_health"`
	} `json:"data"`
	Error struct {
		Code  string `json:"code"`
		Retry bool   `json:"retryable"`
	} `json:"error"`
}

func (s session) run(parent context.Context, args ...string) (result, error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	argv := append(args, "--json")
	for {
		var out result
		cmd := s.command(ctx, s.binary, argv...)
		body, e := cmd.Output()
		if e == nil {
			if json.Unmarshal(body, &out) != nil {
				return out, errors.New("invalid CLI output")
			}
			return out, nil
		}
		var exit *exec.ExitError
		if !errors.As(e, &exit) || json.Unmarshal(exit.Stderr, &out) != nil || !out.Error.Retry ||
			out.Error.Code != "rule_busy" && out.Error.Code != "core_unavailable" {
			return out, fmt.Errorf("fixture CLI %s failed (%s): %w", args[0], out.Error.Code, e)
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func elapsed(start time.Time) float64 { return float64(time.Since(start)) / float64(time.Millisecond) }
func value(ctx context.Context, exe string, args ...string) (float64, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	if exe == resourceProbe {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
		cmd.WaitDelay = 5 * time.Second
	}
	b, e := cmd.Output()
	if e != nil {
		return 0, e
	}
	return strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
}
func rss(ctx context.Context, pid int) (float64, error) {
	n, e := value(ctx, "/bin/ps", "-o", "rss=", "-p", strconv.Itoa(pid))
	if e != nil || n <= 0 {
		return 0, fmt.Errorf("cannot sample RSS for PID %d", pid)
	}
	return n * 1024, nil
}

func (s session) commit(ctx context.Context, args ...string) error {
	preview, e := s.run(ctx, args...)
	if e != nil {
		return e
	}
	_, e = s.run(ctx, "apply", preview.Data.Preflight)
	return e
}

func (s session) load(ctx context.Context, f *coreFixture, url string, supervisor int, m measurements) error {
	if e := s.commit(ctx, "profile", "add", url+"/0.yaml"); e != nil {
		return e
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		usage, e := rss(ctx, supervisor)
		if e != nil {
			return e
		}
		m["probe_peak_memory_bytes"] = max(m["probe_peak_memory_bytes"], usage)
		if f.finished.Load() != 0 {
			state, e := s.run(ctx, "status")
			if e != nil {
				return e
			}
			if state.Data.Queue.Count == nodes && state.Data.Queue.Stale != nil && *state.Data.Queue.Stale == 0 {
				if f.peak.Load() == 0 || f.peak.Load() > 32 {
					return errors.New("unexpected Delay Probe concurrency")
				}
				m["probe_first_pass_ms"] = float64(f.finished.Load()-f.started.Load()) / float64(time.Millisecond)
				m["probe_peak_concurrency"] = float64(f.peak.Load())
				m["probe_stale_ratio"] = *state.Data.Queue.Stale
				break
			}
		}
		if time.Now().After(deadline) {
			return errors.New("Delay Probes did not finish within their deadline")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	for i := 1; i < profiles; i++ {
		if e := s.commit(ctx, "profile", "add", fmt.Sprintf("%s/%d.yaml", url, i)); e != nil {
			return e
		}
	}
	p, e := s.run(ctx, "profile", "list")
	if e != nil {
		return e
	}
	n, e := s.run(ctx, "proxy", "list", "PROXY")
	if e != nil {
		return e
	}
	r, e := s.run(ctx, "rule", "list")
	if e != nil {
		return e
	}
	if len(p.Data.Profiles) != profiles || len(n.Data.Nodes) != nodes || len(r.Data.Rules) != rules {
		return errors.New("incomplete paginated application projection")
	}
	old := ruleText(rules - 1)
	start := time.Now()
	if e = s.commit(ctx, "rule", "replace", old, strings.TrimSuffix(old, "PROXY")+"DIRECT"); e != nil {
		return e
	}
	m["rule_single_mutation_20000_ms"] = elapsed(start)
	if _, e = s.run(ctx, "proxy", "list", "PROXY"); e != nil {
		return e
	}
	return nil
}

func makeSession(binary string) (session, error) {
	absolute, e := filepath.Abs(binary)
	if e != nil {
		return session{}, e
	}
	root, e := os.MkdirTemp("/tmp", "ratash-bench-")
	if e != nil {
		return session{}, e
	}
	if e = os.WriteFile(filepath.Join(root, ".benchmark"), nil, 0600); e != nil {
		os.RemoveAll(root)
		return session{}, e
	}
	return session{root, absolute}, nil
}
