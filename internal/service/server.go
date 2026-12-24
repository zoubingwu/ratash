package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/state"
)

// Run handles installed process modes only. The ordinary CLI cannot change
// service paths, the installer-selected owner or the service's trust policy.
func Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return os.ErrInvalid
	}
	switch args[0] {
	case "__core-guardian":
		return guardian(ctx, args[1:])
	case "__core-service":
		return runInstalled(ctx, args[1:])
	}
	return os.ErrInvalid
}

type server struct {
	uid        uint32
	sid        string
	cli        os.FileInfo
	binary     asset
	geo        geoWorker
	owner      chan struct{}
	candidates chan *candidate
	control    string
}

type generationState struct {
	Schema   int    `json:"schema_version"`
	Owner    uint64 `json:"owner_generation"`
	Instance uint64 `json:"core_instance_generation"`
}

// The exclusive listener and single owner serialize the V1 high-water marks.
// Reserve an instance durably even when the following spawn fails.
func (s *server) reserve(owner bool) (uint64, error) {
	path := filepath.Join(s.control, "generation-state-v1.json")
	g := generationState{Schema: 1}
	if e := readJSON(path, &g); e != nil && !os.IsNotExist(e) {
		return 0, e
	}
	if g.Schema != 1 {
		return 0, errInvalid
	}
	value := &g.Instance
	if owner {
		value = &g.Owner
	}
	*value++
	if *value == 0 {
		return 0, errInvalid
	}
	b, e := json.Marshal(g)
	if e != nil {
		return 0, e
	}
	return *value, state.Atomic(path, b)
}

func (s *server) serve(parent context.Context, ready func()) error {
	var e error
	s.cli, e = os.Lstat(cliPath)
	if e != nil || !s.cli.Mode().IsRegular() || !trusted(s.cli) || !validInstall() {
		return os.ErrPermission
	}
	s.binary, e = identify(corePath, maxBinary)
	if e != nil {
		return e
	}
	if e = ensureDirectory(runtimeRoot, 0711); e != nil {
		return e
	}
	s.control = filepath.Join(runtimeRoot, "control")
	if e = ensureDirectory(s.control, 0711); e != nil {
		return e
	}
	if requireDirectory(installedGeo.root) != nil {
		return ErrGeo
	}
	if e = ensureDirectory(installedGeo.cache, 0755); e != nil {
		return e
	}
	listener, e := s.listen()
	if e != nil {
		return e
	}
	defer listener.Close()

	s.geo = geoWorker{installedGeo, make(chan geoRequest, 4)}
	s.owner = make(chan struct{}, 1)
	if runtime.GOOS == "darwin" {
		s.candidates = make(chan *candidate)
	}
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	wg.Go(func() { s.geo.run(ctx) })
	defer wg.Wait()
	defer cancel()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	entries, _ := os.ReadDir(runtimeRoot)
	for _, entry := range entries {
		if id, ok := strings.CutPrefix(entry.Name(), "session-"); ok && entry.IsDir() && validID(id) {
			os.RemoveAll(filepath.Join(runtimeRoot, entry.Name()))
		}
	}
	ready()
	slots := make(chan struct{}, 8)
	for {
		conn, e := listener.Accept()
		if e != nil {
			if ctx.Err() != nil {
				return nil
			}
			return e
		}
		select {
		case slots <- struct{}{}:
			wg.Go(func() {
				defer func() { <-slots }()
				defer conn.Close()
				stop := context.AfterFunc(ctx, func() { conn.Close() })
				defer stop()
				s.handle(ctx, conn)
			})
		default:
			conn.Close()
		}
	}
}

func (s *server) handle(ctx context.Context, c net.Conn) {
	c.SetDeadline(time.Now().Add(10 * time.Second))
	peer, e := s.authorize(c)
	if e != nil || peer.Start == 0 {
		return
	}
	var hello request
	if readMessage(c, &hello, maxManifest) != nil || hello.Version != wireVersion {
		return
	}
	c.SetDeadline(time.Time{})
	if hello.Operation == "refresh" {
		changed, err := s.geo.check(ctx, needs{}, true)
		sendReply(c, response{Changed: changed}, err)
		return
	}
	if hello.Operation == "attach" && s.candidates != nil {
		s.offer(ctx, c, peer, hello.Ticket)
		return
	}
	if hello.Operation != "open" {
		return
	}
	select {
	case s.owner <- struct{}{}:
		defer func() { <-s.owner }()
	default:
		return
	}
	if hello.CoreSize != 0 {
		c.SetDeadline(time.Now().Add(requestTimeout))
		if s.installCore(c, hello.CoreSize) != nil {
			return
		}
		c.SetDeadline(time.Time{})
	}
	if _, e = s.reserve(true); e != nil {
		return
	}
	dir := filepath.Join(runtimeRoot, "session-"+uuid.NewString())
	if os.Mkdir(dir, 0700) != nil {
		return
	}
	defer os.RemoveAll(dir)
	ep := config.Endpoint{Path: controller(s.control), Secret: rand.Text() + rand.Text()}
	// Older V2 clients reject unknown fields. On open, the existing Changed
	// bit advertises that the connection supports changing owners.
	if sendReply(c, response{Endpoint: &ep, Binary: s.binary.SHA, Changed: s.candidates != nil}, nil) != nil {
		return
	}
	session := ownerSession{server: s, ep: ep}
	session.run(ctx, c, dir, peer)
}

func sendReply(c net.Conn, result response, e error) error {
	result.Version = wireVersion
	switch {
	case e == nil:
	case errors.Is(e, ErrTUNPermissionDenied):
		result.Error = "tun_permission_denied"
	case errors.Is(e, ErrTUNUnsupported):
		result.Error = "tun_unsupported"
	case errors.Is(e, ErrGeo):
		result.Error = "geo"
	case errors.Is(e, errInvalid) || errors.Is(e, ErrValidation):
		result.Error = "invalid"
	default:
		result.Error = "unavailable"
	}
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return writeMessage(c, result, maxReply)
}

// Only the reader touches incoming frames. No request queue can accumulate
// provider bytes. EOF also cancels work in progress before releasing ownership.
type operation struct {
	request
	candidate *bundle
}

func (s *ownerSession) readLoop(ctx context.Context, c net.Conn, root string, ch chan<- operation) {
	for {
		c.SetReadDeadline(time.Time{})
		var r request
		if readMessage(c, &r, maxManifest) != nil || r.Version != wireVersion {
			return
		}
		op := operation{request: r}
		if r.Operation == "apply" {
			c.SetReadDeadline(time.Now().Add(requestTimeout))
			var e error
			op.candidate, e = receive(c, root, s.ep, s.binary, r)
			if e != nil {
				return
			}
		}
		select {
		case ch <- op:
		case <-ctx.Done():
			return
		}
	}
}

func (s *ownerSession) run(parent context.Context, c net.Conn, dir string, peer identity) {
	defer s.stop()
	var current *candidate
	for {
		next := s.servePeer(parent, c, dir, peer)
		if current != nil {
			close(current.done)
		}
		if next == nil {
			return
		}
		current, c, peer = next, next.conn, next.peer
	}
}

func (s *ownerSession) servePeer(parent context.Context, c net.Conn, dir string, peer identity) (next *candidate) {
	ctx, cancel := context.WithCancel(parent)
	events := make(chan operation)
	done := make(chan struct{})
	go func() { defer close(done); defer cancel(); s.readLoop(ctx, c, dir, events) }()
	defer func() {
		cancel()
		c.Close()
		<-done
	}()
	liveness := time.NewTicker(5 * time.Second)
	defer liveness.Stop()
	for {
		var exited <-chan struct{}
		if s.child != nil {
			exited = s.child.done
		}
		var retry <-chan time.Time
		if s.retry != nil {
			retry = s.retry.C
		}
		select {
		case <-ctx.Done():
			return
		case <-liveness.C:
			if processStart(peer.PID) != peer.Start {
				return
			}
		case <-exited:
			if s.reap() != nil {
				return
			}
			s.schedule()
		case <-retry:
			s.retry = nil
			s.attempts++
			if e := s.start(ctx, s.current); e != nil {
				s.schedule()
			}
		case op := <-events:
			if op.Operation == "handoff" {
				next = s.transfer(ctx, peer, op)
				if sendReply(c, response{Changed: next != nil}, nil) != nil || next != nil {
					return
				}
				continue
			}
			err := s.execute(ctx, op)
			logs, dropped := s.logs.drain(512 << 10)
			if sendReply(c, response{Status: s.status(), Logs: logs, Dropped: dropped}, err) != nil {
				return
			}
		}
	}
}
