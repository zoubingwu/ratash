package service

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
)

func TestIngressRebuildsAuthorityBeforeAcceptingProviderBytes(t *testing.T) {
	ep := config.Endpoint{Path: controller(t.TempDir()), Secret: "fixture-secret"}
	cfg, e := config.Compile([]byte("proxy-providers:\n  local: {type: file, path: providers/foo.yaml}\nrules: ['MATCH,DIRECT']\n"), nil, ep)
	if e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	provider := []byte("proxies: []\n")
	binary := asset{SHA: hexDigest([]byte("fixture-executable"))}
	submit := func(raw, body []byte, name string) (*bundle, error) {
		var data bytes.Buffer
		if e := writeFrame(&data, raw, maxConfig); e != nil {
			t.Fatal(e)
		}
		if e := writeFrame(&data, body, maxProvider); e != nil {
			t.Fatal(e)
		}
		digest := hexDigest(raw)
		m := &manifest{Config: digest, Binary: binary.SHA, Files: []asset{{name, int64(len(provider)), hexDigest(provider)}}}
		return receive(&data, root, ep, binary, request{Operation: "apply", Generation: 4, Manifest: m, Digest: digest})
	}
	b, e := submit(cfg.YAML, provider, "providers/foo.yaml")
	if e != nil {
		t.Fatal(e)
	}
	got, e := os.ReadFile(filepath.Join(b.dir, "providers", "foo.yaml"))
	if e != nil || !bytes.Equal(got, provider) {
		t.Fatal("provider was not staged independently")
	}
	b.remove()
	altered := bytes.Replace(cfg.YAML, []byte("fixture-secret"), []byte("unexpected"), 1)
	if _, e = submit(altered, provider, "providers/foo.yaml"); e == nil {
		t.Fatal("accepted different controller credentials")
	}
	if _, e = submit(cfg.YAML, []byte("proxies: {}\n"), "providers/foo.yaml"); e == nil {
		t.Fatal("accepted a changed provider")
	}
	for _, name := range []string{"../outside", "providers/file.yaml", "./config.yaml", "CON", "a:stream", "Country.mmdb"} {
		if _, e = submit(cfg.YAML, provider, name); e == nil {
			t.Fatalf("accepted provider substitution %q", name)
		}
	}
	if entries, e := os.ReadDir(root); e != nil || len(entries) != 0 {
		t.Fatalf("staging files survived rejected upload: %v", e)
	}
}

func TestGuardianContainsExactChildOnControlEOF(t *testing.T) {
	if os.Getenv("RATASH_TEST_GUARDED_CHILD") == "1" {
		os.Stdout.WriteString("ready\n")
		time.Sleep(30 * time.Second)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.Command(os.Args[0], "-test.run=^TestGuardianContainsExactChildOnControlEOF$")
	cmd.Env = append(os.Environ(), "RATASH_TEST_GUARDED_CHILD=1")
	cmd.Dir = t.TempDir()
	control, signal := io.Pipe()
	defer signal.Close()
	stdout, send := io.Pipe()
	defer stdout.Close()
	result := make(chan error, 1)
	go func() { result <- guard(ctx, cmd, control, send, io.Discard); send.Close() }()
	var hello identity
	if e := readMessage(stdout, &hello, 1024); e != nil {
		t.Fatal(e)
	}
	if hello.Version != 1 || hello.PID == os.Getpid() || hello.Start == 0 || processStart(hello.PID) != hello.Start {
		t.Fatal("guardian reported the wrong child identity")
	}
	var line [6]byte
	if _, e := io.ReadFull(stdout, line[:]); e != nil || string(line[:]) != "ready\n" {
		t.Fatalf("child process log was not delivered: %v", e)
	}
	signal.Close()
	select {
	case e := <-result:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("guardian did not reap its child")
	}
	if processStart(hello.PID) == hello.Start {
		t.Fatal("guarded process survived control EOF")
	}
}

func TestOwnerSessionBoundedDeliveryAndDisconnect(t *testing.T) {
	a, b := net.Pipe()
	session := &ownerSession{server: &server{}, ep: config.Endpoint{Path: filepath.Join(t.TempDir(), "unused.sock")}}
	client := &Client{conn: a}
	line := strings.Repeat("x", 64<<10)
	for range 70 {
		session.logs.add([]Log{{Instance: 7, Source: "stdout", Message: line}}, 0)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	root := t.TempDir()
	go func() {
		defer close(done)
		session.run(ctx, b, root, identity{1, os.Getpid(), processStart(os.Getpid())})
	}()
	for i := range 8 {
		if instance, e := client.Status(ctx); e != nil || instance != 0 {
			t.Fatalf("unexpected status: %d %v", instance, e)
		}
		lines, drops := client.DrainLogs()
		if len(lines) != 8 || lines[0].Message != line || i == 0 && drops != 6 || i > 0 && drops != 0 {
			t.Fatalf("incorrect log batch %d with %d losses", len(lines), drops)
		}
	}
	if e := client.Close(); e != nil {
		t.Fatal(e)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("owner lease survived disconnect")
	}
}
