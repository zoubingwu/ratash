// Package service separates the privileged Core runtime from the Supervisor.
// All product state, user paths and Profile handling stay in the latter.
package service

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
)

// This is the private installed CLI/service protocol. The public V1 IPC
// protocol is independent. Each request and reply has a bounded length prefix.
const wireVersion = 2

type request struct {
	Version    int
	Operation  string
	CoreSize   int64     `json:",omitempty"`
	Generation uint64    `json:",omitempty"`
	Manifest   *manifest `json:",omitempty"`
	Needs      needs     `json:",omitempty"`
	Digest     string    `json:",omitempty"`
	Ticket     string    `json:",omitempty"`
	Instance   uint64    `json:",omitempty"`
}

type manifest struct {
	Config string
	Binary string
	GeoID  string
	Files  []asset
}
type response struct {
	Generation uint64 `json:",omitempty"`
	Digest     string `json:",omitempty"`
	Version    int
	Error      string           `json:",omitempty"`
	Endpoint   *config.Endpoint `json:",omitempty"`
	Binary     string           `json:",omitempty"`
	Changed    bool             `json:",omitempty"`
	Status     *status          `json:",omitempty"`
	Logs       []Log            `json:",omitempty"`
	Dropped    uint64           `json:",omitempty"`
}
type status struct {
	PID       int
	Instance  uint64
	Pending   bool
	Attempts  int
	BackoffMS int64
}

func readFrame(r io.Reader, limit int64) ([]byte, error) {
	var size uint32
	if e := binary.Read(r, binary.BigEndian, &size); e != nil {
		return nil, e
	}
	if size == 0 || int64(size) > limit {
		return nil, errInvalid
	}
	b := make([]byte, int(size))
	_, e := io.ReadFull(r, b)
	return b, e
}
func writeFrame(w io.Writer, b []byte, limit int64) error {
	if len(b) == 0 || int64(len(b)) > limit {
		return errInvalid
	}
	if e := binary.Write(w, binary.BigEndian, uint32(len(b))); e != nil {
		return e
	}
	n, e := w.Write(b)
	if e == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return e
}
func readMessage(r io.Reader, v any, limit int64) error {
	b, e := readFrame(r, limit)
	if e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		return errInvalid
	}
	return nil
}
func writeMessage(w io.Writer, v any, limit int64) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return writeFrame(w, b, limit)
}

const (
	maxReply       = 4 << 20 // 512 KiB of log data, including worst-case JSON escaping.
	requestTimeout = 40 * time.Second
)
