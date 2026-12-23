//go:build !darwin || local_unsigned

package service

import "io"

func LaunchBundledCLI() error                             { return nil }
func bundledCore(*request) (func(io.Writer) error, error) { return nil, nil }
func (*server) installCore(io.Reader, int64) error        { return errInvalid }
