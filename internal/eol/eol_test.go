package eol

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL)
	return c
}

func TestLookupImage(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/postgresql.json":
			_, _ = w.Write([]byte(`[{"cycle":"16","eol":"2099-01-01"},{"cycle":"12","eol":"2024-11-14"},{"cycle":"15","eol":false}]`))
		case "/debian.json":
			_, _ = w.Write([]byte(`[{"cycle":"12","eol":"2026-06-30"},{"cycle":"10","eol":true}]`))
		default:
			http.NotFound(w, r)
		}
	})

	if l := c.LookupImage(context.Background(), "library/postgres", "12-alpine"); l == nil || l.Cycle != "12" || l.EOL.Year() != 2024 {
		t.Errorf("postgres:12-alpine = %+v", l)
	}
	if l := c.LookupImage(context.Background(), "postgres", "15"); l == nil || !l.EOL.IsZero() {
		t.Errorf("postgres:15 = %+v, want a cycle without an EOL date", l)
	}
	if l := c.LookupImage(context.Background(), "debian", "bookworm"); l == nil || l.Cycle != "12" {
		t.Errorf("debian:bookworm = %+v", l)
	}
	if l := c.LookupImage(context.Background(), "debian", "10"); l == nil || l.EOL.Year() != 1970 {
		t.Errorf("debian:10 (eol=true) = %+v, want epoch (already EOL)", l)
	}
	if l := c.LookupImage(context.Background(), "unknown", "1"); l != nil {
		t.Errorf("unknown image = %+v, want nil", l)
	}
}

func TestLookupRuntime(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/python.json" {
			_, _ = w.Write([]byte(`[{"cycle":"3.11","eol":"2027-10-31"},{"cycle":"3.9","eol":"2025-10-31"}]`))
			return
		}
		http.NotFound(w, r)
	})
	if l := c.LookupRuntime(context.Background(), "python", "3.9.7"); l == nil || l.Cycle != "3.9" {
		t.Errorf("python 3.9.7 = %+v", l)
	}
	if l := c.LookupRuntime(context.Background(), "python", "3.9"); l == nil || l.Cycle != "3.9" {
		t.Errorf("python 3.9 = %+v", l)
	}
	if l := c.LookupRuntime(context.Background(), "python", "2.7"); l != nil {
		t.Errorf("python 2.7 = %+v, want nil (no cycle)", l)
	}
}

func TestLookupRunner(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/github-actions-runner-images.json" {
			_, _ = w.Write([]byte(`[{"cycle":"Ubuntu 20.04","eol":"2025-04-15"},{"cycle":"macOS 13","eol":"2025-12-04"},{"cycle":"Ubuntu 24.04","eol":false},{"cycle":"Windows Server 2022","eol":"2031-10-14"},{"cycle":"Windows Server 2019","eol":"2025-06-30"}]`))
			return
		}
		http.NotFound(w, r)
	})
	for label, want := range map[string]string{
		"ubuntu-20.04":     "Ubuntu 20.04",
		"macos-13-xlarge":  "macOS 13",
		"windows-2019":     "Windows Server 2019",
		"ubuntu-20.04-arm": "Ubuntu 20.04",
	} {
		if l := c.LookupRunner(context.Background(), label); l == nil || l.Cycle != want {
			t.Errorf("LookupRunner(%q) = %+v, want cycle %q", label, l, want)
		}
	}
	if l := c.LookupRunner(context.Background(), "ubuntu-latest"); l != nil {
		t.Errorf("ubuntu-latest = %+v, want nil", l)
	}
	if l := c.LookupRunner(context.Background(), "self-hosted"); l != nil {
		t.Errorf("self-hosted = %+v, want nil", l)
	}
}
