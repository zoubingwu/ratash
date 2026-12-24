// Package lifecycle binds each local Supervisor to a private state root,
// a process creation identity and a random instance token.
package lifecycle

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	ratash "github.com/zoubingwu/ratash"
	"github.com/zoubingwu/ratash/internal/control"
	"github.com/zoubingwu/ratash/internal/ipc"
	"github.com/zoubingwu/ratash/internal/state"
)

type object = map[string]any
type process struct {
	PID   int    `json:"pid"`
	Start string `json:"start_identity"`
}

type owner struct {
	Release string  `json:"release,omitempty"`
	Schema  int     `json:"schema_version"`
	Process process `json:"process"`
	Token   string  `json:"instance_token"`
}

func Root() (string, error) {
	if dir, ok := os.LookupEnv("RATASH_STATE_DIR"); ok {
		if !filepath.IsAbs(dir) || filepath.Dir(filepath.Clean(dir)) == filepath.Clean(dir) {
			return "", os.ErrInvalid
		}
		return filepath.Clean(dir), nil
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "ratash"), nil
	case "linux":
		base := os.Getenv("XDG_STATE_HOME")
		if !filepath.IsAbs(base) {
			base = filepath.Join(home, ".local", "state")
		}
		return filepath.Join(base, "ratash"), nil
	default:
		base := os.Getenv("LOCALAPPDATA")
		if !filepath.IsAbs(base) {
			return "", os.ErrInvalid
		}
		return filepath.Join(base, "ratash"), nil
	}
}

func ensure(root string) error {
	if e := os.MkdirAll(root, 0700); e != nil {
		return e
	}
	info, e := os.Lstat(root)
	if e != nil || !info.IsDir() || !validStateRoot(root, info) {
		return os.ErrPermission
	}
	return nil
}

func acquire(root, name string) (*os.File, error) {
	if e := ensure(root); e != nil {
		return nil, e
	}
	path := filepath.Join(root, "."+name+".lease")
	if info, e := os.Lstat(path); e == nil && (!info.Mode().IsRegular() || !private(info)) {
		return nil, os.ErrPermission
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if err := lock(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func readOwner(root string) (owner, error) {
	var o owner
	dir := filepath.Join(root, "supervisor.lock")
	info, e := os.Lstat(dir)
	if e != nil {
		return o, e
	}
	if !info.IsDir() || !private(info) {
		return o, os.ErrPermission
	}
	path := filepath.Join(dir, "owner.json")
	info, e = os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || !private(info) || info.Size() > 4096 {
		return o, os.ErrPermission
	}
	b, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(b, &o) != nil || o.Schema != 1 || o.Process.PID <= 0 || o.Process.Start == "" || uuid.Validate(o.Token) != nil {
		return owner{}, os.ErrInvalid
	}
	return o, nil
}

func (o owner) alive() bool {
	return o.Process.Start != "" && identity(o.Process.PID) == o.Process.Start
}

func (o owner) remove(root string) {
	if current, e := readOwner(root); e != nil || current != o {
		return
	}
	dir := filepath.Join(root, "supervisor.lock")
	os.Remove(filepath.Join(dir, "owner.json"))
	os.Remove(dir)
}

func publish(root string) (owner, error) {
	pid := os.Getpid()
	o := owner{ratash.Version, 1, process{pid, identity(pid)}, uuid.NewString()}
	if o.Process.Start == "" {
		return owner{}, os.ErrInvalid
	}
	if prev, e := readOwner(root); e == nil {
		if prev.alive() {
			return owner{}, os.ErrExist
		}
		prev.remove(root)
	} else if !os.IsNotExist(e) {
		return owner{}, e
	}
	pending, e := os.MkdirTemp(root, ".supervisor-*")
	if e != nil {
		return owner{}, e
	}
	defer os.Remove(pending)
	path := filepath.Join(pending, "owner.json")
	defer os.Remove(path)
	b, _ := json.Marshal(o)
	if e = state.Atomic(path, b); e != nil {
		return owner{}, e
	}
	return o, os.Rename(pending, filepath.Join(root, "supervisor.lock"))
}

func fail(code, message string) object {
	return object{"error": object{"code": code, "message": message, "retryable": code == "supervisor_unavailable" || code == "operation_unavailable"}}
}

func unavailable() object {
	return fail("supervisor_unavailable", "The Ratash Supervisor IPC endpoint is unavailable")
}

func endpoint(root string) string    { return filepath.Join(root, "supervisor.sock") }
func controlPath(root string) string { return filepath.Join(root, "supervisor-control.sock") }
func Follow(ctx context.Context, op string, p object, emit func(object) error) error {
	root, e := Root()
	if e != nil {
		return e
	}
	return ipc.Follow(ctx, endpoint(root), op, p, emit)
}

func Call(ctx context.Context, op string, p object) (object, error) {
	root, e := Root()
	if e != nil {
		return fail("internal", "The Ratash process environment could not be initialized"), nil
	}
	switch op {
	case "start", "stop", "restart":
		ctx, cancel := context.WithTimeout(ctx, 115*time.Second)
		defer cancel()
		return lifecycle(ctx, root, op), nil
	default:
		result, err := ipc.Call(ctx, endpoint(root), op, p)
		if errors.Is(err, ipc.ErrContact) {
			switch op {
			case "log_history", "log_stats", "log_status", "log_clear", "log_config":
				if lease, e := acquire(root, "supervisor"); e == nil {
					defer lease.Close()
					raw, e := json.Marshal(control.OfflineHistory(ctx, root, op, p))
					if e != nil {
						return nil, e
					}
					dec := json.NewDecoder(bytes.NewReader(raw))
					dec.UseNumber()
					var reply object
					e = dec.Decode(&reply)
					return reply, e
				}
			}
			return unavailable(), nil
		}
		return result, err
	}
}

func query(ctx context.Context, root string) object {
	response, e := ipc.Call(ctx, endpoint(root), "get_status", nil)
	if e != nil {
		return nil
	}
	data, _ := response["data"].(object)
	if data["output"] != "status" {
		return nil
	}
	m, _ := data["data"].(object)
	return m
}

// Pause stops the current Supervisor for a verified installer without changing
// the user's connection request. Resume checks that request again after installation.
func Pause(ctx context.Context) bool {
	root, err := Root()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return lifecycle(ctx, root, "pause")["error"] == nil
}

// Resume only consumes an explicit request. A delayed desktop wake must never
// reverse a stop that won the lifecycle lease first.
func Resume(ctx context.Context) bool {
	root, err := Root()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 115*time.Second)
	defer cancel()
	return lifecycle(ctx, root, "resume")["error"] == nil
}

func connectionRequested(root string) bool {
	if _, err := os.Stat(filepath.Join(root, "state", "manifest.json")); err != nil {
		return false
	}
	path := filepath.Join(root, "connection")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || !private(info) || info.Size() != int64(len("connect")) {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && string(data) == "connect"
}

func lifecycle(ctx context.Context, root, op string) object {
	gate, e := acquire(root, "lifecycle")
	// A user disconnect may arrive while an automatic launch is handshaking.
	for op == "stop" && errors.Is(e, os.ErrExist) {
		select {
		case <-ctx.Done():
			return unavailable()
		case <-time.After(100 * time.Millisecond):
			gate, e = acquire(root, "lifecycle")
		}
	}
	if e != nil {
		if errors.Is(e, os.ErrExist) {
			return fail("operation_unavailable", "another Supervisor lifecycle operation is running")
		}
		return fail("internal", "The Ratash state directory is unavailable")
	}
	defer gate.Close()
	switch op {
	case "pause":
		op = "stop"
	case "resume":
		if !connectionRequested(root) {
			return nil
		}
		op = "start"
	default:
		desired := "connect"
		if op == "stop" {
			desired = "disconnect"
		}
		if err := state.Atomic(filepath.Join(root, "connection"), []byte(desired)); err != nil {
			return fail("internal", "Could not save the connection preference")
		}
	}
	status := query(ctx, root)
	changed := false
	if status != nil {
		o, e := readOwner(root)
		if e != nil || !o.alive() {
			return unavailable()
		}
		core, ok := status["core"].(object)
		sup, valid := status["supervisor"].(object)
		if !ok || !valid {
			return fail("internal", "Invalid Supervisor instance")
		}
		if op == "start" {
			return outcome(op, false, status)
		}
		response, e := ipc.Call(ctx, controlPath(root), "shutdown", object{"pid": o.Process.PID, "start_identity": o.Process.Start, "instance_token": o.Token, "instance_generation": core["instance_generation"]})
		if e != nil || response["data"] != o.Token {
			return fail("supervisor_unavailable", "The Supervisor could not confirm shutdown")
		}
		if waitForExit(ctx, root, o) != nil {
			return fail("supervisor_unavailable", "The Supervisor did not stop in time")
		}
		changed = true
		sup["lifecycle"] = "stopped"
		core["lifecycle"] = "stopped"
		delete(core, "pid")
		delete(core, "instance_generation")
		status["tun"] = object{"requested": true, "capable": false, "effective": false, "reason": "core_unavailable"}
		status["stream_health"] = object{"traffic": "disconnected", "connections": "disconnected", "logs": "disconnected"}
	}
	if status == nil {
		if o, err := readOwner(root); err == nil && o.alive() {
			return unavailable()
		} else if err != nil && !os.IsNotExist(err) {
			return unavailable()
		}
	}
	if op == "stop" {
		if status == nil {
			status = control.Stopped()
		}
	} else if status == nil || op == "restart" {
		if err := launch(ctx, root); err != nil {
			if errors.Is(err, errReconnecting) {
				return fail("core_unavailable", err.Error())
			}
			if errors.Is(err, control.ErrPermission) {
				return fail("tun_permission_denied", err.Error())
			}
			if errors.Is(err, control.ErrUnsupported) {
				return fail("tun_unsupported", err.Error())
			}
			return fail("core_unavailable", "The Ratash Supervisor could not start. Check the Core service and saved configuration.")
		}
		if status = query(ctx, root); status == nil {
			return unavailable()
		}
		changed = true
	}
	return outcome(op, changed, status)
}

func outcome(op string, changed bool, status object) object {
	return object{"data": object{"output": "lifecycle", "data": object{"action": op, "changed": changed, "status": status}}}
}

func waitForExit(ctx context.Context, root string, prior owner) error {
	limit := time.NewTimer(10 * time.Second)
	defer limit.Stop()
	for {
		o, e := readOwner(root)
		if os.IsNotExist(e) {
			return nil
		}
		if e == nil && o != prior {
			return os.ErrExist
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-limit.C:
			return context.DeadlineExceeded
		case <-time.After(25 * time.Millisecond):
		}
	}
}

var errReconnecting = errors.New("The Core is unavailable. Ratash will keep trying until disconnected.")

func launch(ctx context.Context, root string) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	read, write, e := os.Pipe()
	if e != nil {
		return e
	}
	defer read.Close()
	cmd := exec.Command(exe, "__supervisor")
	background(cmd)
	cmd.Stdout = write
	if e = cmd.Start(); e != nil {
		write.Close()
		return e
	}
	write.Close()
	defer cmd.Process.Release()
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(io.LimitReader(read, 128)).ReadString('\n')
		ready <- strings.TrimSpace(line)
	}()
	select {
	case token := <-ready:
		switch token {
		case "core_unavailable":
			return errReconnecting
		case "tun_permission_denied":
			return control.ErrPermission
		case "tun_unsupported":
			return control.ErrUnsupported
		}
		o, err := readOwner(root)
		if err != nil || token != o.Token || o.Process.PID != cmd.Process.Pid || !o.alive() {
			return os.ErrInvalid
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(90 * time.Second):
		return context.DeadlineExceeded
	}
}

func Serve(parent context.Context, open func(context.Context) (control.Runtime, error), ready io.Writer) error {
	root, e := Root()
	if e != nil {
		return e
	}
	lease, e := acquire(root, "supervisor")
	if e != nil {
		return e
	}
	defer lease.Close()
	return serve(parent, root, ready, func(ctx context.Context) (*control.Supervisor, error) {
		return control.Open(ctx, root, open)
	}, nil)
}

func serve(parent context.Context, root string, ready io.Writer, start func(context.Context) (*control.Supervisor, error), started func()) error {
	o, e := publish(root)
	if e != nil {
		return e
	}
	defer o.remove(root)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	listener, e := ipc.Listen(endpoint(root))
	if e != nil {
		return e
	}
	defer listener.Close()
	shutdown, e := ipc.Listen(controlPath(root))
	if e != nil {
		return e
	}
	defer shutdown.Close()
	app, e := start(ctx)
	if e != nil {
		return e
	}
	defer app.Close()
	file := filepath.Join(root, "instance.json")
	publishInfo := func() error {
		id := app.Identity()
		var core any
		if id.PID > 0 && id.Instance != 0 {
			if started := identity(id.PID); started != "" {
				core = object{"pid": id.PID, "process_start_identity": started, "control_endpoint": id.Endpoint, "runtime_generation": id.Generation, "core_instance_generation": id.Instance}
			}
		}
		info := object{"schema_version": 1, "supervisor": o.Process, "instance_token": o.Token, "started_at_unix_ms": id.Started, "socket_path": endpoint(root), "protocol_version": 1, "active_profile_id": id.Profile, "managed_core": core}
		b, _ := json.Marshal(info)
		return state.Atomic(file, b)
	}
	if e = publishInfo(); e != nil {
		return e
	}
	defer os.Remove(file)
	done := make(chan error, 3)
	go func() {
		for {
			select {
			case <-ctx.Done():
				done <- nil
				return
			case <-app.IdentityChanged():
				if err := publishInfo(); err != nil {
					done <- err
					return
				}
			}
		}
	}()
	go func() { done <- ipc.Serve(ctx, listener, app.Handle) }()
	go func() {
		done <- ipc.Serve(ctx, shutdown, func(ctx context.Context, op string, p object, reply func(object) error) {
			handoff := op == "handoff" && len(p) == 5
			if (!handoff && (op != "shutdown" || len(p) != 4)) || p["instance_token"] != o.Token || p["pid"] != json.Number(strconv.Itoa(o.Process.PID)) || p["start_identity"] != o.Process.Start || !o.alive() {
				return
			}
			core := app.Status()["core"].(object)
			if instance, ok := core["instance_generation"].(uint64); ok {
				if p["instance_generation"] != json.Number(strconv.FormatUint(instance, 10)) {
					return
				}
			} else if p["instance_generation"] != nil {
				return
			}
			if handoff {
				ticket, _ := p["ticket"].(string)
				instance, _ := core["instance_generation"].(uint64)
				if !app.Handoff(ctx, ticket, instance) {
					return
				}
			}
			if reply(object{"data": o.Token}) == nil || handoff {
				cancel()
			}
		})
	}()
	token := o.Token
	if err := app.StartupError(); err != nil {
		token = "core_unavailable"
		var failure interface{ CodeName() string }
		if errors.As(err, &failure) {
			switch failure.CodeName() {
			case "tun_permission_denied", "tun_unsupported":
				token = failure.CodeName()
			}
		}
	}
	_, e = io.WriteString(ready, token+"\n")
	if e != nil {
		cancel()
	}
	if started != nil {
		started()
	}
	first := <-done
	cancel()
	return errors.Join(e, first, <-done, <-done)
}
