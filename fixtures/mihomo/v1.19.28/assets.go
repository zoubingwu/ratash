// Package pinned contains version-bound Core configuration and Geo data policy.
package pinned

import _ "embed"

//go:embed geodata-manifest.json
var GeoData []byte

//go:embed config-policy.yaml
var Policy []byte
