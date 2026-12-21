//go:build darwin || windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"time"
)

// Use the OS HTTPS client for the infrequent release check. The executable
// path and endpoints are fixed, and the body is bounded by the caller.
func fetch(ctx context.Context, url string, limit time.Duration, read func(io.Reader) error) error {
	tool := "/usr/bin/curl"
	if runtime.GOOS == "windows" {
		tool = `C:\Windows\System32\curl.exe`
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, "--disable", "--silent", "--fail", "--location",
		"--proto", "=https", "--proto-redir", "=https", "--max-redirs", "9", "--connect-timeout", "10",
		"--user-agent", "Ratash/"+version, "--write-out", "%{stderr}%{http_code}", url)
	background(cmd)
	var code bytes.Buffer
	cmd.Stderr = &code
	body, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return networkError
	}
	readErr := read(body)
	if readErr != nil {
		body.Close()
	}
	err = cmd.Wait()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("GitHub Releases timed out. Try again later.")
	}
	switch code.String() {
	case "429":
		return errors.New("GitHub rate limit reached. Try again later.")
	case "", "000":
		return networkError
	case "200":
		if readErr != nil {
			return readErr
		}
		if err != nil {
			return networkError
		}
		return nil
	default:
		return fmt.Errorf("GitHub Releases returned HTTP %s.", code.String())
	}
}
