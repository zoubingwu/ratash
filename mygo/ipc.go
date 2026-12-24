package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// The desktop talks only to the user Supervisor. Starting it and refreshing
// Geo data require the installed CLI, even beside a development build.
type client struct {
	root     string
	seq      atomic.Uint64
	resuming atomic.Bool
}

func stateDir() string {
	if p, ok := os.LookupEnv("RATASH_STATE_DIR"); ok {
		if !filepath.IsAbs(p) {
			return ""
		}
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	switch runtime.GOOS {
	case "linux":
		base := os.Getenv("XDG_STATE_HOME")
		if !filepath.IsAbs(base) {
			base = filepath.Join(home, ".local/state")
		}
		return filepath.Join(base, "ratash")
	case "windows":
		if base := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(base) {
			return filepath.Join(base, "ratash")
		}
		return ""
	}
	return filepath.Join(home, "Library/Application Support/ratash")
}

var (
	errReply   = errors.New("Unexpected reply from Ratash. Check that the app and service are up to date.")
	errContact = errors.New("Lost contact with the Supervisor.")
)

type failure struct {
	Code, Message string
	Details       struct{ Recovery struct{ Status string } }
}

func (f *failure) Error() string {
	switch f.Details.Recovery.Status {
	case "succeeded":
		return f.Message + " The previous configuration was restored."
	case "pending":
		return f.Message + " Recovery is still in progress."
	case "failed":
		return f.Message + " Recovery failed. Check the Core status before retrying."
	case "not_required":
		return f.Message + " The saved configuration is unchanged."
	}
	return f.Message
}

type header struct {
	Version int    `json:"protocol_version"`
	ID      uint64 `json:"request_id"`
}

type request struct {
	header
	Op      string `json:"operation"`
	Payload any    `json:"payload"`
}

type response[T any] struct {
	header
	Data  T
	Error *failure
}

type output[T any] struct {
	Output string
	Data   *T
}

type packet struct {
	net.Conn
	header
	stop func() bool
}

func (p *packet) close() { p.stop(); p.Close() }

func (cl *client) encode(op string, payload any) (header, []byte, error) {
	if cl.root == "" {
		return header{}, nil, errors.New("Could not locate Ratash state.")
	}
	h := header{1, cl.seq.Add(1)}
	if payload == nil {
		payload = struct{}{}
	}
	data, err := json.Marshal(request{h, op, payload})
	if err != nil || len(data) > 256<<10 {
		return header{}, nil, errReply
	}
	return h, data, nil
}

func (cl *client) open(ctx context.Context, op string, payload any, timeout time.Duration) (*packet, error) {
	h, data, err := cl.encode(op, payload)
	if err != nil {
		return nil, err
	}
	dial, cancel := context.WithTimeout(ctx, min(timeout, 15*time.Second))
	defer cancel()
	c, err := connect(dial, filepath.Join(cl.root, "supervisor.sock"))
	if err != nil {
		return nil, errContact
	}
	p := &packet{c, h, context.AfterFunc(ctx, func() { c.Close() })}
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(data)))
	buf := net.Buffers{size[:], data}
	if err = c.SetDeadline(time.Now().Add(timeout)); err == nil {
		_, err = buf.WriteTo(c)
	}
	if err != nil {
		p.close()
		return nil, errContact
	}
	return p, nil
}

// One buffer per in-flight read. A paginated read reuses it across requests.
func readFrame(r io.Reader, buf *[]byte) ([]byte, error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, errContact
	}
	n := int(binary.BigEndian.Uint32(size[:]))
	if n == 0 || n > 132<<20 {
		return nil, errReply
	}
	if cap(*buf) < n {
		*buf = make([]byte, n, n+n/8)
	}
	frame := (*buf)[:n]
	if _, err := io.ReadFull(r, frame); err != nil {
		return nil, errContact
	}
	return frame, nil
}

func (p *packet) read(buf *[]byte, dst any) error {
	frame, err := readFrame(p, buf)
	if err != nil {
		return err
	}
	if json.Unmarshal(frame, dst) != nil {
		return errReply
	}
	return nil
}

func call[T any](ctx context.Context, cl *client, op string, payload any, timeout time.Duration, buf *[]byte) (T, error) {
	var r response[T]
	p, err := cl.open(ctx, op, payload, timeout)
	if err != nil {
		return r.Data, err
	}
	defer p.close()
	if err = p.read(buf, &r); err != nil {
		return r.Data, err
	}
	if r.header != p.header {
		return r.Data, errReply
	}
	if r.Error != nil {
		return r.Data, r.Error
	}
	return r.Data, nil
}

type action struct {
	op, profile, url, group, node, mode string
	generation                          uint64
}

type fields map[string]any

func (a action) params() (fields, string, time.Duration) {
	const slow = 180 * time.Second
	const apply = 55 * time.Second
	switch a.op {
	case "profile_add":
		return fields{"subscription_url": a.url}, "profile_mutation", slow
	case "profile_refresh":
		return fields{"profile": a.profile}, "status", slow
	case "profile_use", "profile_remove":
		return fields{"profile": a.profile}, "profile_mutation", apply
	case "routing_mode":
		return fields{"expected_generation": a.generation, "mode": a.mode}, "routing_mode", apply
	case "proxy_select":
		return fields{"expected_generation": a.generation, "group": a.group, "node": a.node}, "proxy_selection", apply
	case "delay_probe":
		p := fields{"expected_generation": a.generation}
		if a.node != "" {
			p["node"] = a.node
		}
		return p, "status", 15 * time.Second
	}
	return nil, "", 0
}

func command(ctx context.Context, args ...string) *exec.Cmd {
	exe := "/usr/local/bin/ratash"
	if runtime.GOOS == "windows" {
		exe = `C:\Program Files\Ratash\ratash.exe`
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	background(cmd)
	return cmd
}

func lifecycleResult(op string, out []byte, err error) error {
	// Current CLIs write failures to stderr. Also accept older stdout replies.
	var stderr []byte
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		stderr = exit.Stderr
	}
	for _, data := range [][]byte{stderr, out} {
		var reply struct{ Error *failure }
		if len(data) > 0 && json.Unmarshal(data, &reply) == nil && reply.Error != nil && reply.Error.Message != "" {
			return reply.Error
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("Could not " + op + " Ratash. Check that the Ratash CLI is installed.")
	}
	if err != nil {
		return errors.New("Could not " + op + " Ratash.")
	}
	return nil
}

func (cl *client) run(ctx context.Context, a action) error {
	if cl.root == "" {
		return errors.New("Could not locate Ratash state.")
	}
	if a.op == "start" || a.op == "restart" || a.op == "stop" {
		life, cancel := context.WithTimeout(ctx, 180*time.Second)
		defer cancel()
		out, err := command(life, a.op, "--json").Output()
		return lifecycleResult(a.op, out, err)
	}
	params, want, timeout := a.params()
	if want == "" {
		return errReply
	}
	var buf []byte
	for _, delay := range [...]time.Duration{0, 25, 75, 150} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay * time.Millisecond):
			}
		}
		result, err := call[output[struct{}]](ctx, cl, a.op, params, timeout, &buf)
		// Only rule_busy guarantees the mutation never began.
		if f, ok := err.(*failure); ok && f.Code == "rule_busy" && delay != 150 {
			continue
		}
		if err != nil {
			return err
		}
		if result.Output != want || result.Data == nil {
			return errReply
		}
		return nil
	}
	return errReply
}

func refreshGeo(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if data, err := command(ctx, "__refresh-geo").Output(); err == nil {
		switch strings.TrimSpace(string(data)) {
		case "current":
			return "No changes"
		case "updated":
			return "Updated · Applies on reconnect"
		}
	}
	return "Could not update Geo data. Try again later."
}

func (cl *client) wantsConnection() bool {
	if cl.root == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(cl.root, "state", "manifest.json")); err != nil {
		return false
	}
	path := filepath.Join(cl.root, "connection")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len("connect")) {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && string(data) == "connect"
}

// The installed CLI rechecks intent under the lifecycle lease. A subscription
// change must neither kill the launch handshake nor start a second one.
func (cl *client) resume(ctx context.Context) {
	if !cl.resuming.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer cl.resuming.Store(false)
		life, cancel := context.WithTimeout(ctx, 180*time.Second)
		defer cancel()
		_ = command(life, "__resume").Run()
	}()
}

// The successor must survive desktop exit. The installed helper independently
// checks the release, connection intent and incumbent under the lifecycle lease.
func (cl *client) upgradeSupervisor(version string) {
	if !cl.wantsConnection() {
		return
	}
	var owner struct{ Release string }
	data, err := os.ReadFile(filepath.Join(cl.root, "supervisor.lock", "owner.json"))
	if err != nil || json.Unmarshal(data, &owner) != nil || owner.Release == "" || owner.Release == version {
		return
	}
	_ = command(context.Background(), "__supervisor", "--handoff").Run()
}

func (cl *client) stopped() bool {
	if cl.root == "" {
		return false
	}
	path := filepath.Join(cl.root, "supervisor.lock")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return true
	}
	var owner struct{ Process struct{ PID int } }
	data, err := os.ReadFile(filepath.Join(path, "owner.json"))
	return err == nil && json.Unmarshal(data, &owner) == nil && owner.Process.PID > 0 && gone(owner.Process.PID)
}
