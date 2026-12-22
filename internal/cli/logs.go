package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/zoubingwu/ratash/internal/ipc"
)

type logRecord struct {
	Sequence  uint64 `json:"sequence"`
	Timestamp uint64 `json:"timestamp_unix_ms"`
	Level     string `json:"level"`
	Source    string `json:"source"`
	Message   string `json:"message"`
}

func singleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if control(r) {
			return ' '
		}
		return r
	}, s)
}

var errGap = errors.New("log tail required")
var errOutput = errors.New("log output failed")

type logWriter struct {
	out           io.Writer
	json          bool
	after         any
	filter, level string
}

func parseLog(m object) (logRecord, *failure) {
	seq, validSeq := unsigned(m["sequence"])
	timestamp, validTime := unsigned(m["timestamp_unix_ms"])
	message, validText := m["message"].(string)
	level, source := str(m["level"]), str(m["source"])
	if !validSeq || !validTime || !validText || len(message) > 64<<10 ||
		(level != "debug" && level != "info" && level != "warn" && level != "error") ||
		(source != "core_api" && source != "stdout" && source != "stderr" && source != "supervisor") {
		return logRecord{}, protocol("The Supervisor IPC log record is invalid")
	}
	return logRecord{seq, timestamp, level, source, message}, nil
}

func (l *logWriter) write(m object) error {
	r, f := parseLog(m)
	if f != nil {
		return f
	}
	l.after = r.Sequence
	if l.level != "" && l.level != r.Level || !strings.Contains(strings.ToLower(r.Message), l.filter) {
		return nil
	}
	var err error
	if l.json {
		err = encode(l.out, envelope{Version: 1, Event: &r})
	} else {
		_, err = fmt.Fprintf(l.out, "%d %-5s %-8s %s\n", r.Timestamp, strings.ToUpper(r.Level), r.Source, singleLine(r.Message))
	}
	if err != nil {
		return errOutput
	}
	return nil
}

func (l *logWriter) receive(frame object) error {
	if f := responseError(frame); f != nil {
		return f
	}
	switch frame["stream"] {
	case "heartbeat":
		return nil
	case "logs":
		item := obj(frame["item"])
		switch item["kind"] {
		case "record":
			return l.write(obj(item["record"]))
		case "gap":
			return errGap
		}
	}
	return protocol("The Supervisor IPC log stream is invalid")
}

// A gap terminates this subscription. Read a bounded tail and subscribe from
// its horizon, including any records skipped because of the tail byte limit.
func (l *logWriter) recover(ctx context.Context, call callFunc) error {
	tail, f := request(ctx, call, "log_tail", object{"after_sequence": l.after})
	if f != nil {
		return f
	}
	rows := array(tail["records"])
	horizon := tail["sequence_horizon"]
	if rows == nil || len(rows) > 256 || horizon != nil && !isUint(horizon) {
		return protocol("The Supervisor IPC log tail is invalid")
	}
	if tail["gap"] == true {
		if l.json {
			if err := encode(l.out, envelope{Version: 1, Gap: true}); err != nil {
				return errOutput
			}
		} else if _, err := fmt.Fprintln(l.out, "Log stream gap. Resuming from recent records."); err != nil {
			return errOutput
		}
	}
	for _, v := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := l.write(obj(v)); err != nil {
			return err
		}
	}
	l.after = horizon
	return nil
}

func (f *failure) Error() string { return f.Message }

func (in invocation) followLogs(ctx context.Context, stdout, stderr io.Writer, call callFunc, follow streamFunc) int {
	jsonMode := in.json
	if in.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, in.timeout)
		defer cancel()
	}
	l := logWriter{out: stdout, json: jsonMode, filter: in.filter, level: in.level}
	for ctx.Err() == nil {
		err := follow(ctx, "follow_logs", object{"after_sequence": l.after}, l.receive)
		if ctx.Err() == nil && errors.Is(err, errGap) {
			err = l.recover(ctx, call)
			if err == nil {
				continue
			}
		}
		if in.timeout > 0 && ctx.Err() == context.DeadlineExceeded {
			return 0
		}
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return 130
		}
		if errors.Is(err, errOutput) {
			return 70
		}
		if f, ok := errors.AsType[*failure](err); ok {
			return f.write(stderr, jsonMode, true)
		}
		if errors.Is(err, ipc.ErrProtocol) {
			return protocol("The Supervisor IPC log stream is invalid").write(stderr, jsonMode, true)
		}
		f := unavailable()
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			f.Message = "The Supervisor IPC connection closed before responding"
		} else if l.after != nil {
			f.Message = "The Supervisor IPC log stream disconnected"
		}
		return f.write(stderr, jsonMode, true)
	}
	return 130
}

func (in invocation) logTail(ctx context.Context, call callFunc) (object, *failure) {
	body, f := request(ctx, call, "log_tail", object{})
	if f != nil {
		return nil, f
	}
	rows := array(body["records"])
	if rows == nil || len(rows) > 256 {
		return nil, protocol("The Supervisor IPC log tail is invalid")
	}
	records := make([]logRecord, 0, len(rows))
	for _, v := range rows {
		r, err := parseLog(obj(v))
		if err != nil {
			return nil, err
		}
		if (in.level == "" || in.level == r.Level) && strings.Contains(strings.ToLower(r.Message), in.filter) {
			records = append(records, r)
		}
	}
	if len(rows) > 0 {
		body["earliest_unix_ms"] = obj(rows[0])["timestamp_unix_ms"]
		body["latest_unix_ms"] = obj(rows[len(rows)-1])["timestamp_unix_ms"]
	}
	body["truncated"] = body["gap"] == true || len(records) > in.tail
	body["records"] = records[max(0, len(records)-in.tail):]
	return body, nil
}
