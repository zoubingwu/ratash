package service

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
	"go.yaml.in/yaml/v3"
)

// CheckRoutes runs on the unprivileged Supervisor side of the service
// boundary. Never send the temporary listener configuration to Runtime Apply.
func (c *Client) CheckRoutes(ctx context.Context, cfg *config.Config, selections []state.Selection, requiredGroup, extra string) ([]mihomo.Check, error) {
	c.write.Lock()
	defer c.write.Unlock()
	v := c.prepared
	if v == nil || v.Config != hexDigest(cfg.YAML) || extra != "" && !mihomo.ValidCheckHost(extra) {
		return nil, ErrValidation
	}
	// Keep Unix controller paths below the platform socket path limit.
	parent := ""
	if runtime.GOOS != "windows" {
		parent = "/tmp"
	}
	dir, err := os.MkdirTemp(parent, "ratash-check-")
	if err != nil {
		return nil, ErrUnavailable
	}
	defer os.RemoveAll(dir)
	if _, err = installedGeo.stage(dir, v.GeoID, required(cfg.Needs)); err != nil {
		return nil, ErrGeo
	}
	for _, a := range v.Files {
		file, err := os.Open(filepath.Join(v.dir, a.Name))
		if err != nil {
			return nil, ErrValidation
		}
		data, err := io.ReadAll(io.LimitReader(file, a.Size+1))
		file.Close()
		if err != nil || int64(len(data)) != a.Size || hexDigest(data) != a.SHA || writeNew(dir, a.Name, data) != nil {
			return nil, ErrValidation
		}
	}
	return trial(ctx, corePath, dir, cfg, selections, requiredGroup, extra)
}

func trial(ctx context.Context, executable, dir string, cfg *config.Config, selections []state.Selection, requiredGroup, extra string) ([]mihomo.Check, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, ErrUnavailable
	}
	addr := l.Addr().(*net.TCPAddr)
	defer l.Close()
	key := rand.Text()
	endpoint := config.Endpoint{Path: controller(dir), Secret: rand.Text()}
	raw, err := trialConfig(cfg.YAML, endpoint, addr.Port, key)
	if err != nil || writeNew(dir, "config.yaml", raw) != nil {
		return nil, ErrValidation
	}
	env, err := trialEnvironment()
	if err != nil {
		return nil, ErrUnavailable
	}
	cmd := coreCommand(executable, dir, false, env)
	l.Close()
	if ctx.Err() != nil || cmd.Start() != nil {
		return nil, ErrUnavailable
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer func() { cmd.Process.Kill(); <-done }()
	api := mihomo.New(endpoint.Path, endpoint.Secret)
	defer api.Close()
	ready, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// A new Core can reset its first proxy connections while initializing
	// providers. Require a stable listener before testing the routes once.
	stable := false
	for {
		controllerReady := api.Ready(ready) == nil
		ok := controllerReady && mihomo.ProxyReady(ready, addr.String())
		if ok && stable {
			break
		}
		stable = ok
		select {
		case <-time.After(75 * time.Millisecond):
		case <-done:
			return nil, ErrUnavailable
		case <-ready.Done():
			if ok {
				return nil, ErrUnavailable
			}
			if !controllerReady {
				return nil, mihomo.ErrControllerNotReady
			}
			return nil, mihomo.ErrProxyNotReady
		}
	}
	restored := requiredGroup == ""
	if len(selections) > 0 {
		view, err := api.Catalog(ctx, cfg.Order, 0, nil)
		if err != nil {
			return nil, ErrUnavailable
		}
		for _, sel := range selections {
			group, node := view.Saved(sel.Group, sel.ID)
			// A refresh may retire a group or Node. In that case the Managed
			// Core also falls back to the group's current default.
			if group == nil || !group.Selectable || node.ID == nil || node.Availability != "available" {
				continue
			}
			if api.Select(ctx, group.Name, node.Name) != nil {
				return nil, ErrUnavailable
			}
			if group.ID == requiredGroup {
				restored = true
			}
		}
	}
	// An explicit Node change must test the requested Node itself.
	if !restored {
		return nil, ErrUnavailable
	}
	proxy := &url.URL{Scheme: "http", Host: addr.String(), User: url.UserPassword("ratash", key)}
	rows := mihomo.CheckRoutes(ctx, proxy, extra)
	if api.Ready(ctx) != nil {
		return rows, ErrUnavailable
	}
	return rows, nil
}

func trialConfig(raw []byte, ep config.Endpoint, port int, key string) ([]byte, error) {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil || doc == nil {
		return nil, ErrValidation
	}
	delete(doc, "external-controller-unix")
	delete(doc, "external-controller-pipe")
	field := "external-controller-unix"
	if runtime.GOOS == "windows" {
		field = "external-controller-pipe"
	}
	doc[field] = ep.Path
	doc["secret"] = ep.Secret
	doc["tun"] = map[string]bool{"enable": false}
	doc["allow-lan"] = false
	doc["bind-address"] = "127.0.0.1"
	delete(doc, "mixed-port")
	delete(doc, "socks-port")
	doc["port"] = port
	doc["authentication"] = []string{"ratash:" + key}
	return yaml.Marshal(doc)
}
