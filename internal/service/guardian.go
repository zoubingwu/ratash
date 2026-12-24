package service

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Identity is captured by the process that owns the child handle. If the
// guardian itself crashes, the service must not signal a subsequently reused PID.
type identity struct {
	Version int
	PID     int
	Start   uint64
}

func coreCommand(executable, dir string, validate bool, env []string) *exec.Cmd {
	args := []string{"-d", dir, "-f", filepath.Join(dir, "config.yaml")}
	if validate {
		args = append(args, "-t")
	}
	cmd := exec.Command(executable, args...)
	cmd.Dir = dir
	cmd.Env = env
	configureCommand(cmd)
	return cmd
}
func validateCommand(ctx context.Context, executable, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := coreCommand(executable, dir, true, cleanEnvironment())
	if ctx.Err() != nil || cmd.Start() != nil {
		return ErrValidation
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e := <-done:
		if e != nil {
			return ErrValidation
		}
		return nil
	case <-ctx.Done():
		cmd.Process.Kill()
		<-done
		return ctx.Err()
	}
}

// The guardian is the only holder of the Core child handle. Loss of the
// service's pipe, even before the PID handshake completes, must stop the Core.
func guardian(ctx context.Context, args []string) error {
	if len(args) != 3 || !filepath.IsAbs(args[0]) || !validDigest(args[1]) || !validDigest(args[2]) {
		return errInvalid
	}
	dir := args[0]
	session := filepath.Dir(dir)
	id, ok := strings.CutPrefix(filepath.Base(session), "session-")
	if !ok || !validID(id) || filepath.Dir(session) != runtimeRoot ||
		!strings.HasPrefix(filepath.Base(dir), "generation-") ||
		requireDirectory(session) != nil || requireDirectory(dir) != nil {
		return os.ErrPermission
	}
	executable := filepath.Join(dir, coreName)
	a, e := identify(executable, maxBinary)
	if e != nil || a.SHA != args[1] {
		return errInvalid
	}
	configuration, e := identify(filepath.Join(dir, "config.yaml"), maxConfig)
	if e != nil || configuration.SHA != args[2] {
		return errInvalid
	}
	if e = containGuardian(); e != nil {
		return e
	}
	return guard(ctx, coreCommand(executable, dir, false, cleanEnvironment()), os.Stdin, os.Stdout, os.Stderr)
}

func guard(ctx context.Context, cmd *exec.Cmd, control io.Reader, stdout, stderr io.Writer) error {
	lost := make(chan struct{})
	go func() { var b [1]byte; control.Read(b[:]); close(lost) }()
	output, w, e := os.Pipe()
	if e != nil {
		return e
	}
	defer output.Close()
	cmd.Stdout, cmd.Stderr = w, stderr
	e = cmd.Start()
	w.Close()
	if e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stop := func() {
		terminate(cmd.Process)
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	}
	pid := cmd.Process.Pid
	start := processStart(pid)
	if start == 0 || writeMessage(stdout, identity{1, pid, start}, 1024) != nil {
		stop()
		return ErrUnavailable
	}
	// Output follows the identity frame. Never let a broken service pipe leave a
	// child blocked on a full log buffer.
	broken := make(chan struct{})
	go func() {
		if _, err := io.Copy(stdout, output); err != nil {
			close(broken)
		}
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	case <-lost:
	case <-broken:
	}
	stop()
	return nil
}

type process struct {
	guardian *os.Process
	control  io.WriteCloser
	identity
	done chan struct{}
}

func launch(ctx context.Context, b *bundle, instance uint64, logs *logQueue) (*process, error) {
	self, e := os.Executable()
	if e != nil {
		return nil, e
	}
	cmd := exec.Command(self, "__core-guardian", b.dir, b.assets[len(b.assets)-1].SHA, b.key.digest)
	cmd.Env = cleanEnvironment()
	configureCommand(cmd)
	input, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	output, w, e := os.Pipe()
	if e != nil {
		input.Close()
		return nil, e
	}
	cmd.Stdout = w
	stderr, errWriter, e := os.Pipe()
	if e != nil {
		input.Close()
		output.Close()
		w.Close()
		return nil, e
	}
	cmd.Stderr = errWriter
	e = cmd.Start()
	w.Close()
	errWriter.Close()
	if e != nil {
		input.Close()
		output.Close()
		stderr.Close()
		return nil, e
	}
	child := &process{guardian: cmd.Process, control: input, done: make(chan struct{})}
	go func() { cmd.Wait(); close(child.done) }()
	handoff := make(chan identity, 1)
	go func() {
		defer output.Close()
		var id identity
		if readMessage(output, &id, 1024) != nil {
			handoff <- identity{}
			return
		}
		handoff <- id
		logs.capture(output, instance, "stdout")
	}()
	go func() { defer stderr.Close(); logs.capture(stderr, instance, "stderr") }()
	select {
	case id := <-handoff:
		if id.Version == 1 && id.PID > 0 && id.Start != 0 && id.Start == processStart(id.PID) {
			child.identity = id
			return child, nil
		}
	case <-ctx.Done():
	}
	child.stop()
	return nil, ErrUnavailable
}

func (p *process) alive() bool {
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *process) stop() error {
	if p == nil {
		return nil
	}
	p.control.Close()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		if p.PID != 0 {
			p.killExact()
		}
		p.guardian.Kill()
		select {
		case <-p.done:
		case <-time.After(time.Second):
			return ErrUnavailable
		}
	}
	return p.killExact()
}
func (p *process) killExact() error {
	if p.PID == 0 || p.Start == 0 || processStart(p.PID) != p.Start {
		return nil
	}
	child, e := os.FindProcess(p.PID)
	if e != nil {
		return e
	}
	defer child.Release()
	if processStart(p.PID) != p.Start {
		return nil
	}
	child.Kill()
	deadline := time.Now().Add(time.Second)
	for processStart(p.PID) == p.Start {
		if time.Now().After(deadline) {
			return ErrUnavailable
		}
		time.Sleep(15 * time.Millisecond)
	}
	return nil
}
