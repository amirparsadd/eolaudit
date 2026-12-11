// Package checks runs the datasource checks over scanned dependencies and
// produces findings.
package checks

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

// Checker checks one kind of dependency against one datasource.
type Checker interface {
	// Check returns findings; it must soft-fail (return fewer findings, not an
	// error) when an upstream is unavailable.
	Check(ctx context.Context, deps []dep.Dep) []verdict.Finding
}

var httpClient = &http.Client{Timeout: 20 * time.Second}

// getJSON performs a GET and decodes the body as JSON. The status is 0 on a
// transport error, res.StatusCode otherwise (a non-200 body is not decoded).
func getJSON(ctx context.Context, url string, headers map[string]string, out any) (status int, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode, nil
	}
	return http.StatusOK, json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

// getText performs a GET and returns the body as a string ("" on any error).
func getText(ctx context.Context, url string, headers map[string]string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return ""
	}
	return string(data)
}
