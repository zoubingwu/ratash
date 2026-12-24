// Package ipc implements the V1 length-prefixed, same-user local transport.
package ipc

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Object = map[string]any
type Handler = func(context.Context, string, Object, func(Object) error)

const (
	requestLimit  = 256 << 10
	responseLimit = 132 << 20
)

var ErrContact = errors.New("the Supervisor endpoint is unavailable")
var ErrProtocol = errors.New("invalid Ratash IPC frame")
var serial atomic.Uint64

type request struct {
	Version   int    `json:"protocol_version"`
	ID        uint64 `json:"request_id"`
	Operation string `json:"operation"`
	Payload   Object `json:"payload"`
}

func send(c net.Conn, v any, limit int) error {
	data, err := json.Marshal(v)
	if err != nil || len(data) > limit {
		return ErrProtocol
	}
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(data)))
	frames := net.Buffers{size[:], data}
	if err = c.SetWriteDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return err
	}
	_, err = frames.WriteTo(c)
	return err
}

func receive(c net.Conn, v any, limit int) error {
	var size [4]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(size[:])
	if n == 0 || n > uint32(limit) {
		return ErrProtocol
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(c, data); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		return ErrProtocol
	}
	return nil
}

func Call(ctx context.Context, path, op string, payload Object) (Object, error) {
	var result Object
	err := exchange(ctx, path, op, payload, false, func(m Object) error { result = m; return nil })
	return result, err
}

func Follow(ctx context.Context, path, op string, payload Object, consume func(Object) error) error {
	return exchange(ctx, path, op, payload, true, consume)
}

func exchange(ctx context.Context, path, op string, payload Object, stream bool, consume func(Object) error) error {
	dial, cancel := context.WithTimeout(ctx, 15*time.Second)
	c, err := connect(dial, path)
	cancel()
	if err != nil {
		return errors.Join(ErrContact, err)
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if payload == nil {
		payload = Object{}
	}
	id := serial.Add(1)
	if err = send(c, request{1, id, op, payload}, requestLimit); err != nil {
		return err
	}
	deadline := time.Now().Add(15 * time.Second)
	switch op {
	case "log_history", "log_status", "log_stats":
		deadline = time.Now().Add(120 * time.Second)
	case "profile_add", "profile_refresh", "preflight_profile_add", "preflight_profile_refresh":
		deadline = time.Now().Add(180 * time.Second)
	case "preflight_config_import", "preflight_profile_remove", "apply_change":
		deadline = time.Now().Add(150 * time.Second)
	case "run_delay_probe", "preflight_proxy_select", "preflight_profile_use", "preflight_rule_add", "preflight_rule_replace", "preflight_rule_remove", "profile_use", "profile_remove", "proxy_select", "rule_add", "rule_replace", "rule_remove", "shutdown":
		deadline = time.Now().Add(55 * time.Second)
	}
	for {
		if stream {
			deadline = time.Now().Add(30 * time.Second)
		}
		if err = c.SetReadDeadline(deadline); err != nil {
			return err
		}
		var m Object
		if err = receive(c, &m, responseLimit); err != nil {
			return err
		}
		if m["protocol_version"] != json.Number("1") || m["request_id"] != json.Number(strconv.FormatUint(id, 10)) {
			return ErrProtocol
		}
		if err = consume(m); err != nil || !stream || m["error"] != nil {
			return err
		}
	}
}

// Serve admits a bounded number of readers. Each stream writes directly to
// its socket. Slow clients cannot retain an unbounded queue or block a producer.
func Serve(ctx context.Context, l net.Listener, handle Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	defer l.Close()
	slots := make(chan struct{}, 32)
	streams := make(chan struct{}, 3)
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		wg.Go(func() {
			defer func() { <-slots }()
			defer c.Close()
			if !authorized(c) {
				return
			}
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(ctx, func() { c.Close() })
			defer stop()
			if c.SetReadDeadline(time.Now().Add(15*time.Second)) != nil {
				return
			}
			var req request
			if receive(c, &req, requestLimit) != nil {
				return
			}
			reply := func(m Object) error {
				m["protocol_version"] = 1
				m["request_id"] = req.ID
				return send(c, m, responseLimit)
			}
			fail := func(code, message string) {
				_ = reply(Object{"error": Object{"code": code, "message": message, "retryable": false}})
			}
			if req.Version != 1 {
				fail("protocol_mismatch", "The Ratash IPC protocol version is not supported")
				return
			}
			if req.Payload == nil || req.Operation == "" {
				fail("usage", "Invalid request")
				return
			}
			stream := strings.HasPrefix(req.Operation, "subscribe_") || req.Operation == "follow_logs"
			if stream {
				select {
				case streams <- struct{}{}:
					defer func() { <-streams }()
				default:
					fail("operation_unavailable", "The subscription limit was reached")
					return
				}
			}
			// A disconnected caller cannot approve a change after a long probe.
			history := req.Operation == "log_history" || req.Operation == "log_stats" || req.Operation == "log_status"
			if stream || history || req.Operation == "run_delay_probe" || strings.HasPrefix(req.Operation, "preflight_") || req.Operation == "apply_change" {
				c.SetReadDeadline(time.Time{})
				go func() { var b [1]byte; _, _ = c.Read(b[:]); cancel() }()
			}
			handle(ctx, req.Operation, req.Payload, reply)
		})
	}
}
