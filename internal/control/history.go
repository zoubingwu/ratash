package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/zoubingwu/ratash/internal/loghistory"
)

// OfflineHistory runs under the Supervisor singleton lease. A disconnected
// user can inspect or erase history without resuming a saved connection.
func OfflineHistory(ctx context.Context, root, op string, p object) object {
	store := loghistory.Open(root)
	defer store.Close()
	return history(ctx, store, op, p)
}

func history(ctx context.Context, store *loghistory.Store, op string, p object) object {
	invalid := object{"error": fail("usage", "Invalid log history options")}
	var data any
	var err error
	switch op {
	case "log_clear":
		if len(p) != 0 {
			return invalid
		}
		err = store.Clear()
		data = object{"cleared": true}
	case "log_config":
		if len(p) == 0 {
			return invalid
		}
		for key, v := range p {
			if v == nil {
				return invalid
			}
			switch key {
			case "enabled", "days", "max_mb", "minimum":
			default:
				return invalid
			}
		}
		data, err = store.Configure(p)
		if errors.Is(err, os.ErrInvalid) {
			return invalid
		}
	case "log_history", "log_stats", "log_status":
		var q loghistory.Query
		if op == "log_status" {
			if len(p) != 0 {
				return invalid
			}
		} else {
			for key, v := range p {
				if v == nil {
					return invalid
				}
				switch key {
				case "since", "until", "limit", "offset", "filter", "level":
				default:
					return invalid
				}
			}
			raw, e := json.Marshal(p)
			if e != nil || json.Unmarshal(raw, &q) != nil || !q.Valid() {
				return invalid
			}
		}
		data, err = store.Read(ctx, op, q)
		if errors.Is(err, loghistory.ErrBusy) {
			return object{"error": &failure{"operation_unavailable", "Too many concurrent log queries", true, nil}}
		}
	default:
		return invalid
	}
	if err != nil {
		return object{"error": fail("external_operation_failed", "Could not access local log history")}
	}
	return object{"data": output(op, data)}
}
