package main

import "embed"

//go:embed assets update.sh update.ps1
var resources embed.FS
