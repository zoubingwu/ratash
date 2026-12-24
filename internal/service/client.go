package service

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
)

// Client represents one authenticated Supervisor. The operating system closes
// its connection on owner death, releasing the corresponding guardian.
type Client struct {
	conn              net.Conn
	canTransfer       bool
	ep                config.Endpoint
	binary            string
	rpc               sync.Mutex
	write             sync.Mutex
	prepared          *validation
	current, previous runtimeKey
	mu                sync.Mutex
	state             status
	logs              logQueue
}

type runtimeKey struct {
	generation uint64
	digest     string
}

func Dial(ctx context.Context) (*Client, error) {
	conn, e := connect(ctx)
	if e != nil {
		return nil, ErrUnavailable
	}
	c := &Client{conn: conn}
	hello := request{Operation: "open"}
	upload, e := bundledCore(&hello)
	if e != nil {
		conn.Close()
		return nil, e
	}
	reply, e := c.call(ctx, hello, upload)
	if e != nil || reply.Endpoint == nil || reply.Endpoint.Path == "" || reply.Endpoint.Secret == "" || !validDigest(reply.Binary) {
		conn.Close()
		return nil, ErrUnavailable
	}
	c.ep, c.binary = *reply.Endpoint, reply.Binary
	c.canTransfer = reply.Changed
	return c, nil
}

func RefreshGeo(ctx context.Context) (bool, error) {
	conn, e := connect(ctx)
	if e != nil {
		return false, ErrUnavailable
	}
	defer conn.Close()
	c := &Client{conn: conn}
	r, e := c.call(ctx, request{Operation: "refresh"}, nil)
	return r.Changed, e
}

func (c *Client) Endpoint() config.Endpoint { return c.ep }
func (c *Client) PID() int                  { c.mu.Lock(); defer c.mu.Unlock(); return c.state.PID }
func (c *Client) Restart() (bool, int, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Pending, c.state.Attempts, c.state.BackoffMS
}
func (c *Client) DrainLogs() ([]Log, uint64) { return c.logs.drain(4 << 20) }

func (c *Client) Status(ctx context.Context) (uint64, error) {
	reply, e := c.call(ctx, request{Operation: "status"}, nil)
	if e != nil || reply.Status == nil {
		return 0, ErrUnavailable
	}
	if reply.Status.Pending || reply.Status.PID == 0 && reply.Status.Attempts > 0 {
		return 0, ErrUnavailable
	}
	return reply.Status.Instance, nil
}

func (c *Client) Stop(ctx context.Context) error {
	c.write.Lock()
	defer c.write.Unlock()
	c.discard()
	_, e := c.call(ctx, request{Operation: "stop"}, nil)
	return e
}
func (c *Client) Close() error {
	e := c.conn.Close()
	c.write.Lock()
	defer c.write.Unlock()
	c.discard()
	return e
}
func (c *Client) discard() {
	if c.prepared != nil {
		c.prepared.clear()
		c.prepared = nil
	}
}

func (c *Client) call(ctx context.Context, r request, upload func(io.Writer) error) (response, error) {
	c.rpc.Lock()
	defer c.rpc.Unlock()
	var result response
	if err := ctx.Err(); err != nil {
		return result, err
	}
	r.Version = wireVersion
	header, e := json.Marshal(r)
	if e != nil || len(header) > maxManifest {
		return result, errInvalid
	}
	deadline := time.Now().Add(requestTimeout)
	// Drain each in-flight request on the persistent connection. Interrupting
	// a status read or validation would otherwise tear down the running Core
	// and make a transaction's previous generation unavailable for rollback.
	switch r.Operation {
	case "attach", "ready", "open", "refresh", "stop":
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		stop := context.AfterFunc(ctx, func() { c.conn.Close() })
		defer stop()
	}
	if e = c.conn.SetDeadline(deadline); e != nil {
		return result, ErrUnavailable
	}
	e = writeFrame(c.conn, header, maxManifest)
	if e == nil && upload != nil {
		e = upload(c.conn)
	}
	if e == nil {
		e = readMessage(c.conn, &result, maxReply)
	}
	if e != nil || result.Version != wireVersion {
		c.conn.Close()
		return response{}, ErrUnavailable
	}
	if result.Status != nil {
		c.mu.Lock()
		c.state = *result.Status
		c.mu.Unlock()
	}
	c.logs.add(result.Logs, result.Dropped)
	switch result.Error {
	case "":
		return result, nil
	case "tun_permission_denied":
		return result, ErrTUNPermissionDenied
	case "tun_unsupported":
		return result, ErrTUNUnsupported
	case "invalid":
		return result, ErrValidation
	case "geo":
		return result, ErrGeo
	default:
		return result, ErrUnavailable
	}
}

func (c *Client) Validate(ctx context.Context, cfg *config.Config, providerRoot string) error {
	c.write.Lock()
	defer c.write.Unlock()
	return c.validate(ctx, cfg, providerRoot)
}

type validation struct {
	manifest
	dir, providerRoot string
}

func (v *validation) clear() {
	if v.dir != "" {
		os.RemoveAll(v.dir)
		v.dir = ""
	}
}

func (c *Client) validate(ctx context.Context, cfg *config.Config, root string) error {
	c.discard()
	if cfg == nil || len(cfg.YAML) == 0 || len(cfg.YAML) > maxConfig {
		return ErrValidation
	}
	n := required(cfg.Needs)
	if _, e := c.call(ctx, request{Operation: "prepare", Needs: n}, nil); e != nil {
		return e
	}
	installed, e := identify(corePath, maxBinary)
	if e != nil || installed.SHA != c.binary {
		return ErrUnavailable
	}
	candidates := installedGeo.candidates(n)
	if len(candidates) == 0 {
		return ErrGeo
	}
	for _, id := range candidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		v, e := prepareValidation(ctx, cfg, root, c.binary, id)
		if e == nil {
			c.prepared = v
			return nil
		}
		if e != ErrGeo && e != ErrValidation {
			return e
		}
	}
	return ErrValidation
}

func prepareValidation(ctx context.Context, cfg *config.Config, root, hash, id string) (*validation, error) {
	dir, e := os.MkdirTemp("", "ratash-validate-*")
	if e != nil {
		return nil, ErrValidation
	}
	v := &validation{manifest: manifest{Config: hexDigest(cfg.YAML), Binary: hash, GeoID: id}, dir: dir, providerRoot: root}
	keep := false
	defer func() {
		if !keep {
			v.clear()
		}
	}()
	geo, e := installedGeo.stage(dir, id, required(cfg.Needs))
	if e != nil {
		return nil, ErrGeo
	}
	if e = writeNew(dir, "config.yaml", cfg.YAML); e != nil {
		return nil, ErrValidation
	}
	if len(cfg.Files) > 0 {
		r, err := os.OpenRoot(root)
		if err != nil {
			return nil, ErrValidation
		}
		defer r.Close()
		var total int64
		for _, path := range cfg.Files {
			a, err := copyProvider(r, dir, path)
			total += a.Size
			if err != nil || total > maxConfig {
				return nil, ErrValidation
			}
			v.Files = append(v.Files, a)
		}
	}
	if e = validateCommand(ctx, corePath, dir); e != nil {
		return nil, ErrValidation
	}
	// Only the local provider bytes must survive until Apply. An inactive
	// Profile can remain validated without holding a second secret or database.
	if len(v.Files) != 0 {
		if os.Remove(filepath.Join(dir, "config.yaml")) != nil {
			return nil, ErrValidation
		}
		for _, a := range geo {
			if os.Remove(filepath.Join(dir, a.Name)) != nil {
				return nil, ErrValidation
			}
		}
		keep = true
	}
	return v, nil
}

func copyProvider(root *os.Root, dir, name string) (asset, error) {
	if !safeProvider(name) {
		return asset{}, errInvalid
	}
	path := filepath.FromSlash(name)
	info, e := root.Stat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxProvider {
		return asset{}, errInvalid
	}
	f, e := root.Open(path)
	if e != nil {
		return asset{}, e
	}
	defer f.Close()
	actual, e := f.Stat()
	if e != nil || !os.SameFile(info, actual) {
		return asset{}, errInvalid
	}
	data, e := io.ReadAll(io.LimitReader(f, maxProvider+1))
	if e != nil || int64(len(data)) != info.Size() {
		return asset{}, errInvalid
	}
	if e = writeNew(dir, name, data); e != nil {
		return asset{}, e
	}
	return asset{name, info.Size(), hexDigest(data)}, nil
}

func (c *Client) Apply(ctx context.Context, cfg *config.Config, providerRoot string, generation uint64) error {
	c.write.Lock()
	defer c.write.Unlock()
	if generation == 0 || cfg == nil {
		return ErrValidation
	}
	key := runtimeKey{generation, hexDigest(cfg.YAML)}
	defer c.discard()
	req := request{Operation: "recover", Generation: generation, Digest: key.digest}
	var upload func(io.Writer) error
	fresh := c.prepared != nil && c.prepared.Config == key.digest && c.prepared.providerRoot == providerRoot
	if fresh || key != c.current && key != c.previous {
		if !fresh {
			if e := c.validate(ctx, cfg, providerRoot); e != nil {
				return e
			}
		}
		v := c.prepared
		req.Operation = "apply"
		req.Manifest = &v.manifest
		upload = func(w io.Writer) error {
			if e := writeFrame(w, cfg.YAML, maxConfig); e != nil {
				return e
			}
			for _, a := range v.Files {
				f, e := os.Open(filepath.Join(v.dir, filepath.FromSlash(a.Name)))
				if e != nil {
					return e
				}
				data, e := io.ReadAll(io.LimitReader(f, a.Size+1))
				f.Close()
				if e != nil || int64(len(data)) != a.Size || hexDigest(data) != a.SHA {
					return errInvalid
				}
				if e = writeFrame(w, data, maxProvider); e != nil {
					return e
				}
			}
			return nil
		}
	}
	r, e := c.call(ctx, req, upload)
	if e != nil {
		return e
	}
	if r.Status == nil || r.Status.Instance == 0 || r.Status.PID == 0 {
		return ErrUnavailable
	}
	if key != c.current {
		c.previous, c.current = c.current, key
	}
	return nil
}
