package main

import (
	"io/fs"
	"os"
)

// Development runs use the original artwork. Packaged builds embed it.
var resources fs.FS = os.DirFS("../gui")
