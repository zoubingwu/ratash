package service

import (
	"bufio"
	"io"
	"strings"
	"sync"
	"time"
)

type Log struct {
	Instance uint64
	Source   string
	Message  string
	Time     int64
}

type logQueue struct {
	mu      sync.Mutex
	lines   []Log
	bytes   int
	dropped uint64
}

func (q *logQueue) add(batch []Log, lost uint64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.dropped += lost
	for _, l := range batch {
		if len(l.Message) > 64<<10 {
			q.dropped++
			continue
		}
		for len(q.lines) >= 256 || q.bytes+len(l.Message) > 4<<20 {
			q.bytes -= len(q.lines[0].Message)
			q.lines[0] = Log{}
			q.lines = q.lines[1:]
			q.dropped++
		}
		q.lines = append(q.lines, l)
		q.bytes += len(l.Message)
	}
}
func (q *logQueue) drain(limit int) ([]Log, uint64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var n int
	for n < len(q.lines) && len(q.lines[n].Message) <= limit {
		limit -= len(q.lines[n].Message)
		q.bytes -= len(q.lines[n].Message)
		n++
	}
	lines, lost := q.lines[:n:n], q.dropped
	q.lines, q.dropped = q.lines[n:], 0
	if len(q.lines) == 0 {
		q.lines = nil
	}
	return lines, lost
}
func (q *logQueue) capture(r io.Reader, instance uint64, source string) {
	in := bufio.NewReaderSize(r, 64<<10)
	for {
		line, prefix, e := in.ReadLine()
		if e != nil {
			return
		}
		msg := strings.ToValidUTF8(string(line), "")
		for prefix {
			_, prefix, e = in.ReadLine()
			if e != nil {
				break
			}
		}
		if len(msg) != 0 {
			q.add([]Log{{instance, source, msg, time.Now().UnixMilli()}}, 0)
		}
	}
}
