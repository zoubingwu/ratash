// Package ratash exposes the version shared by the CLI and release tools.
package ratash

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var release string

var Version = strings.TrimSpace(release)
