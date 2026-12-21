//go:build !darwin

package main

import (
	"context"
	"time"
)

func (cl *client) readPage(ctx context.Context, op string, params any, buf *[]byte) (header, []byte, error) {
	p, err := cl.open(ctx, op, params, 15*time.Second)
	if err != nil {
		return header{}, nil, err
	}
	defer p.close()
	frame, err := readFrame(p, buf)
	return p.header, frame, err
}
