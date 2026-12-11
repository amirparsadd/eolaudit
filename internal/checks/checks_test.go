package checks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/eol"
	"github.com/amirparsadd/eolaudit/internal/limit"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

func TestNpmChecker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/request":
			_, _ = w.Write([]byte(`{"dist-tags":{"latest":"2.0.0"},"versions":{"1.0.0":{"deprecated":"use v2"},"2.0.0":{}}}`))
		case "/@scope/pkg":
			_, _ = w.Write([]byte(`{"dist-tags":{"latest":"3.0.0"},"versions":{"3.0.0":{"deprecated":"replaced"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &NpmChecker{Limit: limit.New(0), Registry: srv.URL}
	findings := c.Check(context.Background(), []dep.Dep{
		{Kind: dep.NPM, Name: "request", Version: "1.0.0", File: "package-lock.json"},
		{Kind: dep.NPM, Name: "left-pad", Version: "1.0.0", File: "package-lock.json"},
		{Kind: dep.NPM, Name: "@scope/pkg", Version: "^2.0.0", File: "package.json"},
	})
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2: %+v", len(findings), findings)
	}
	if findings[0].Name != "request" || findings[0].Verdict != verdict.VDeprecated ||
		findings[0].Message == "" {
		t.Errorf("request finding = %+v", findings[0])
	}
	if findings[1].Name != "@scope/pkg" {
		t.Errorf("scoped finding = %+v", findings[1])
	}
}

func TestGoModuleChecker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/github.com/foo/!m/@latest":
			_, _ = w.Write([]byte(`{"Version":"v1.9.0","Time":"2026-01-01T00:00:00Z"}`))
		case "/github.com/foo/!m/@v/v1.9.0.mod":
			_, _ = w.Write([]byte("// Deprecated: use github.com/foo/m/v2 instead.\nmodule github.com/foo/M\n\ngo 1.17\n"))
		case "/github.com/plain/@latest":
			_, _ = w.Write([]byte(`{"Version":"v0.1.0"}`))
		case "/github.com/plain/@v/v0.1.0.mod":
			_, _ = w.Write([]byte("module github.com/plain\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &GoModuleChecker{Limit: limit.New(0), Proxy: srv.URL}
	findings := c.Check(context.Background(), []dep.Dep{
		{Kind: dep.GoModule, Name: "github.com/foo/M", Version: "v1.0.0", File: "go.mod", Line: 5},
		{Kind: dep.GoModule, Name: "github.com/plain", Version: "v0.1.0", File: "go.mod", Line: 6},
	})
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1: %+v", len(findings), findings)
	}
	if findings[0].Name != "github.com/foo/M" || findings[0].Verdict != verdict.VDeprecated ||
		findings[0].Evidence != "in github.com/foo/M@v1.9.0" {
		t.Errorf("finding = %+v", findings[0])
	}
}

func TestCrateChecker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/crates/old/1.0.0" {
			_, _ = w.Write([]byte(`{"version":{"yanked":true,"yank_message":"security regression"}}`))
			return
		}
		if r.URL.Path == "/crates/fine/2.0.0" {
			_, _ = w.Write([]byte(`{"version":{"yanked":false}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := &CrateChecker{Limit: limit.New(0), API: srv.URL}
	findings := c.Check(context.Background(), []dep.Dep{
		{Kind: dep.Crate, Name: "old", Version: "1.0.0", File: "Cargo.lock"},
		{Kind: dep.Crate, Name: "fine", Version: "2.0.0", File: "Cargo.lock"},
	})
	if len(findings) != 1 || findings[0].Name != "old" || findings[0].Verdict != verdict.VUnsupported {
		t.Fatalf("got %+v", findings)
	}
}

func TestPyChecker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/simple/nose/":
			_, _ = w.Write([]byte(`{"project-status":{"status":"archived"}}`))
		case "/simple/inactive/":
			_, _ = w.Write([]byte(`{}`))
		case "/pypi/inactive/json":
			_, _ = w.Write([]byte(`{"info":{"classifiers":["Development Status :: 7 - Inactive"]}}`))
		case "/simple/active/":
			_, _ = w.Write([]byte(`{"project-status":{"status":"active"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &PyChecker{Limit: limit.New(0), Index: srv.URL}
	findings := c.Check(context.Background(), []dep.Dep{
		{Kind: dep.PyPackage, Name: "nose", Version: "1.3.7"},
		{Kind: dep.PyPackage, Name: "inactive", Version: "1.0.0"},
		{Kind: dep.PyPackage, Name: "active", Version: "1.0.0"},
	})
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2: %+v", len(findings), findings)
	}
	if findings[0].Name != "nose" || findings[0].Verdict != verdict.VUnsupported {
		t.Errorf("nose = %+v", findings[0])
	}
	if findings[1].Name != "inactive" || findings[1].Verdict != verdict.VDeprecated {
		t.Errorf("inactive = %+v", findings[1])
	}
}

func TestEOLFinding(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	life := &eol.Life{Product: "postgresql", Cycle: "12", EOL: time.Date(2024, 11, 14, 0, 0, 0, 0, time.UTC)}
	f := verdict.EOLFinding(dep.Dep{Kind: dep.Image, Name: "postgres", Version: "12"}, life, 90, now)
	if f == nil || f.Verdict != verdict.VEol || f.Severity != verdict.SevError {
		t.Fatalf("got %+v", f)
	}
	life.EOL = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	f = verdict.EOLFinding(dep.Dep{}, life, 90, now)
	if f == nil || f.Verdict != verdict.VEolSoon || f.Severity != verdict.SevWarn {
		t.Fatalf("got %+v", f)
	}
	life.EOL = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	if f := verdict.EOLFinding(dep.Dep{}, life, 90, now); f != nil {
		t.Fatalf("far-future EOL produced %+v", f)
	}
}
