package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/zoubingwu/ratash/internal/ipc"
	"github.com/zoubingwu/ratash/internal/state"
)

type object = map[string]any
type callFunc = func(context.Context, string, object) (object, error)
type streamFunc = func(context.Context, string, object, func(object) error) error

type envelope struct {
	Version int        `json:"schema_version"`
	Data    object     `json:"data,omitempty"`
	Error   *failure   `json:"error,omitempty"`
	Gap     bool       `json:"gap,omitempty"`
	Event   *logRecord `json:"event,omitempty"`
}

type failure struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	Details   object `json:"details,omitempty"`
}

const maxJSON = 128 << 20

// Run executes one public CLI invocation. args excludes the executable.
// The IPC callbacks deliver decoded V1 objects with json.Number counters.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, call callFunc, follow streamFunc) int {
	in, usage := parse(args)
	if usage != "" {
		if slices.Contains(args, "--json") {
			return (&failure{Code: "usage", Message: usage}).write(stderr, true, false)
		}
		if _, err := fmt.Fprintln(stderr, usage); err != nil {
			return 70
		}
		return 2
	}
	if in.help != "" {
		if _, err := io.WriteString(stdout, in.help); err != nil {
			return 70
		}
		return 0
	}
	if in.stdin {
		// A terminal or a pipe with an open writer can block past SIGINT.
		// The one-shot process exits on cancellation, releasing the reader.
		input := make(chan string, 1)
		go func() {
			limit := 8192 + 3
			if in.operation == "config_import" {
				limit = state.MaxLocal + 1
			}
			raw, err := io.ReadAll(io.LimitReader(stdin, int64(limit)))
			if err != nil {
				input <- ""
				return
			}
			if in.operation == "config_import" {
				input <- string(raw)
				return
			}
			input <- strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		}()
		var data string
		select {
		case <-ctx.Done():
			return 130
		case data = <-input:
		}
		if in.operation == "config_import" {
			if len(data) == 0 || len(data) > state.MaxLocal || !utf8.ValidString(data) {
				return (&failure{Code: "usage", Message: "Expected 1 to 131072 bytes of UTF-8 YAML"}).write(stderr, in.json, false)
			}
			in.payload["local_yaml"] = data
		} else if !state.ValidURL(data) {
			return (&failure{Code: "invalid_subscription_url", Message: "Expected one HTTP(S) Subscription URL on standard input"}).write(stderr, in.json, false)
		} else {
			in.payload["subscription_url"] = data
		}
	}
	if in.follow {
		return in.followLogs(ctx, stdout, stderr, call, follow)
	}
	body, fail := in.execute(ctx, call)
	if fail != nil {
		return fail.write(stderr, in.json, false)
	}
	if !project(in.output, body) {
		return protocol("The IPC response data is invalid").write(stderr, in.json, false)
	}
	in.scope(body)
	if in.json {
		// Serialize completely before writing. A limit error must never leave
		// an incomplete success document on the caller's stdout.
		var buf bytes.Buffer
		if err := encode(&buf, envelope{Version: 1, Data: body}); err != nil {
			return (&failure{Code: "internal", Message: "The JSON response could not be encoded"}).write(stderr, true, false)
		}
		if buf.Len() > maxJSON {
			return (&failure{Code: "external_operation_failed", Message: fmt.Sprintf("JSON output exceeds the %d-byte limit", maxJSON)}).write(stderr, true, false)
		}
		if _, err := buf.WriteTo(stdout); err != nil {
			return 70
		}
	} else if err := human(stdout, in.output, body); err != nil {
		return 70
	}
	return 0
}

func encode(w io.Writer, e envelope) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(e)
}

func (f *failure) exitCode() int {
	switch f.Code {
	case "usage", "invalid_subscription_url":
		return 2
	case "supervisor_unavailable", "protocol_mismatch":
		return 3
	case "rule_shadowed", "preflight_invalid", "profile_ambiguous", "profile_active", "profile_not_found", "proxy_group_not_found", "node_not_found", "node_ambiguous", "rules_uninitialized", "rule_busy", "rule_not_found", "rule_ambiguous", "rule_already_exists", "policy_target_not_found", "profile_field_unsupported":
		return 4
	case "connectivity_failed", "tun_permission_denied", "tun_unsupported", "core_unavailable", "external_operation_failed", "operation_unavailable":
		return 5
	case "internal":
		return 70
	}
	return 0
}

func (f *failure) write(w io.Writer, jsonMode, stream bool) int {
	var err error
	switch {
	case jsonMode:
		err = encode(w, envelope{Version: 1, Error: f})
	case stream:
		_, err = fmt.Fprintln(w, "Error:", singleLine(f.Message))
	default:
		err = humanError(w, f)
	}
	if err != nil {
		return 70
	}
	return f.exitCode()
}

func protocol(message string) *failure { return &failure{Code: "protocol_mismatch", Message: message} }

func unavailable() *failure {
	return &failure{Code: "supervisor_unavailable", Message: "The Ratash Supervisor IPC endpoint is unavailable", Retryable: true}
}

func responseError(reply object) *failure {
	if reply["error"] == nil {
		return nil
	}
	body := obj(reply["error"])
	retryable, ok := body["retryable"].(bool)
	f := &failure{Code: str(body["code"]), Message: str(body["message"]), Retryable: retryable}
	if f.exitCode() == 0 || !ok || f.Message == "" || reply["data"] != nil {
		return protocol("The IPC response error is invalid")
	}
	if d := obj(body["details"]); d != nil {
		f.Details = errorDetails(d)
		if obj(f.Details["recovery"])["status"] == "failed" {
			f.Retryable = false
		}
	}
	return f
}

func request(ctx context.Context, call callFunc, op string, payload object) (object, *failure) {
	reply, err := call(ctx, op, payload)
	if errors.Is(err, ipc.ErrContact) {
		return nil, unavailable()
	}
	if errors.Is(err, ipc.ErrProtocol) {
		return nil, protocol("The IPC response is invalid")
	}
	if err != nil {
		switch op {
		case "log_clear", "log_config", "apply_change", "start", "stop", "restart", "profile_add", "profile_use", "profile_remove", "proxy_select", "rule_add", "rule_replace", "rule_remove":
			return nil, &failure{Code: "external_operation_failed", Message: "The IPC mutation outcome is unknown. Query current state before retrying."}
		}
		return nil, unavailable()
	}
	if f := responseError(reply); f != nil {
		// Mihomo selects a group member by name. Provider IDs can identify
		// latency samples but cannot disambiguate this selection.
		if (op == "proxy_select" || op == "preflight_proxy_select") && f.Code == "node_ambiguous" {
			return nil, &failure{Code: f.Code, Message: "Multiple providers share this Node name. Choose a uniquely named group member.", Details: object{"selectable": false}}
		}
		return nil, f
	}
	if data := obj(reply["data"]); data != nil {
		return data, nil
	}
	return nil, protocol("The IPC response is invalid")
}
