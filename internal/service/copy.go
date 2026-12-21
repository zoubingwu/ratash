//go:build linux || windows

package service

import "os"

func cloneFile(*os.File, string) error { return os.ErrInvalid }
