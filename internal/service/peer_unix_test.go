//go:build darwin || linux

package service

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestServicePeerIdentityComesFromKernel(t *testing.T) {
	dir, e := os.MkdirTemp("", "ratash-peer-*")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "p")
	listener, e := net.Listen("unix", path)
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	client, e := net.Dial("unix", path)
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	server, e := listener.Accept()
	if e != nil {
		t.Fatal(e)
	}
	defer server.Close()
	uid := uint32(os.Geteuid())
	for _, conn := range []net.Conn{client, server} {
		got, e := peer(conn, uid, nil)
		if e != nil || got.PID != os.Getpid() || got.Start == 0 || got.Start != processStart(os.Getpid()) {
			t.Fatalf("wrong process identity: %+v %v", got, e)
		}
		if _, e = peer(conn, uid+1, nil); e == nil {
			t.Fatal("different UID admitted")
		}
	}
	self, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	image, e := os.Stat(self)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = peer(server, uid, image); e == nil {
		t.Fatal("non-installed peer admitted")
	}
}
