package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

func fetch(ctx context.Context, url string, limit time.Duration, read func(io.Reader) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return invalidRelease
	}
	req.Header.Set("User-Agent", "Ratash/"+version)
	cl := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) >= 10 {
			return networkError
		}
		return nil
	}}
	res, err := cl.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("GitHub Releases timed out. Try again later.")
		}
		return networkError
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode == 403 && res.Header.Get("X-RateLimit-Remaining") == "0" {
		return errors.New("GitHub rate limit reached. Try again later.")
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("GitHub Releases returned HTTP %d.", res.StatusCode)
	}
	return read(res.Body)
}
