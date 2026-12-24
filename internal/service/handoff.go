package service

import (
	"context"
	"net"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
)

// Both connections pass the installed peer check. Only the current owner can
// invite a successor, and only for the live generation and Core instance.
type candidate struct {
	conn   net.Conn
	peer   identity
	ticket string
	done   chan struct{}
}

func (s *server) offer(ctx context.Context, c net.Conn, peer identity, ticket string) {
	if !validDigest(ticket) {
		return
	}
	next := &candidate{c, peer, ticket, make(chan struct{})}
	select {
	case s.candidates <- next:
		<-next.done
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
	}
}

func (s *ownerSession) transfer(ctx context.Context, peer identity, op operation) *candidate {
	if s.candidates == nil || !validDigest(op.Ticket) || s.current == nil || s.current.key.generation != op.Generation ||
		s.instance == 0 || s.instance != op.Instance || !s.child.alive() {
		return nil
	}
	var next *candidate
	select {
	case next = <-s.candidates:
	case <-ctx.Done():
		return nil
	case <-time.After(3 * time.Second):
		return nil
	}
	if next.ticket != op.Ticket || next.peer.PID == peer.PID || !s.confirm(ctx, peer, next) {
		close(next.done)
		return nil
	}
	return next
}

func (s *ownerSession) confirm(ctx context.Context, peer identity, next *candidate) bool {
	c := next.conn
	if c.SetDeadline(time.Now().Add(10*time.Second)) != nil {
		return false
	}
	proposal := response{Endpoint: &s.ep, Binary: s.binary.SHA, Status: s.status(), Generation: s.current.key.generation, Digest: s.current.key.digest}
	if sendReply(c, proposal, nil) != nil {
		return false
	}
	var ack request
	if readMessage(c, &ack, maxManifest) != nil || ack.Version != wireVersion || ack.Operation != "ready" ||
		ack.Instance != s.instance || ctx.Err() != nil || !s.child.alive() || processStart(peer.PID) != peer.Start ||
		processStart(next.peer.PID) != next.peer.Start {
		return false
	}
	if _, err := s.reserve(true); err != nil {
		return false
	}
	return sendReply(c, response{Status: s.status()}, nil) == nil
}

func (c *Client) Handoff(ctx context.Context, ticket string, generation, instance uint64) bool {
	if !c.canTransfer {
		return false
	}
	r, err := c.call(ctx, request{Operation: "handoff", Ticket: ticket, Generation: generation, Instance: instance}, nil)
	return err == nil && r.Changed
}

// Attach never uploads a Core or applies a configuration. The service keeps
// the incumbent connection until the successor has verified the live runtime.
func Attach(ctx context.Context, ticket string, check func(config.Endpoint, uint64, string) error) (*Client, error) {
	conn, err := connect(ctx)
	if err != nil {
		return nil, err
	}
	return attach(ctx, conn, ticket, check)
}

func attach(ctx context.Context, conn net.Conn, ticket string, check func(config.Endpoint, uint64, string) error) (*Client, error) {
	c := &Client{conn: conn}
	r, err := c.call(ctx, request{Operation: "attach", Ticket: ticket}, nil)
	if err != nil || r.Endpoint == nil || r.Status == nil || r.Status.Instance == 0 || !validDigest(r.Binary) ||
		!validDigest(r.Digest) || check(*r.Endpoint, r.Generation, r.Digest) != nil {
		conn.Close()
		return nil, ErrUnavailable
	}
	c.canTransfer = true
	c.ep, c.binary, c.current = *r.Endpoint, r.Binary, runtimeKey{r.Generation, r.Digest}
	ack, err := c.call(ctx, request{Operation: "ready", Instance: r.Status.Instance}, nil)
	if err != nil || ack.Status == nil || ack.Status.Instance != r.Status.Instance {
		conn.Close()
		return nil, ErrUnavailable
	}
	return c, nil
}
