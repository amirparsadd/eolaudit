package checks

import (
	"context"
	"time"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/eol"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

// ImageChecker checks docker base and service images against endoflife.date.
type ImageChecker struct {
	EOL      *eol.Client
	WarnDays int
}

func (c *ImageChecker) Check(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	now := time.Now()
	var out []verdict.Finding
	for _, d := range deps {
		if d.Kind != dep.Image {
			continue
		}
		if d.Version == "" || d.Version == "latest" {
			out = append(out, verdict.Finding{
				Dep: d, Verdict: verdict.VUnpinned, Severity: verdict.SevInfo,
				Message: "image uses a floating tag; pin a version to make EOL checks meaningful",
			})
			continue
		}
		if f := verdict.EOLFinding(d, c.EOL.LookupImage(ctx, d.Name, d.Version), c.WarnDays, now); f != nil {
			out = append(out, *f)
		}
	}
	return out
}

// RuntimeChecker checks language runtime pins (go, rust, python, node)
// against endoflife.date.
type RuntimeChecker struct {
	EOL      *eol.Client
	WarnDays int
}

func (c *RuntimeChecker) Check(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	now := time.Now()
	var out []verdict.Finding
	for _, d := range deps {
		product := runtimeProduct(d.Kind)
		if product == "" {
			continue
		}
		if f := verdict.EOLFinding(d, c.EOL.LookupRuntime(ctx, product, d.Version), c.WarnDays, now); f != nil {
			out = append(out, *f)
		}
	}
	return out
}

func runtimeProduct(k dep.Kind) string {
	switch k {
	case dep.Go:
		return "go"
	case dep.Rust:
		return "rust"
	case dep.Python:
		return "python"
	case dep.Node:
		return "nodejs"
	}
	return ""
}

// RunnerChecker checks GitHub Actions runner labels against
// endoflife.date/github-actions-runner-images.
type RunnerChecker struct {
	EOL      *eol.Client
	WarnDays int
}

func (c *RunnerChecker) Check(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	now := time.Now()
	var out []verdict.Finding
	for _, d := range deps {
		if d.Kind != dep.Runner {
			continue
		}
		if f := verdict.EOLFinding(d, c.EOL.LookupRunner(ctx, d.Name), c.WarnDays, now); f != nil {
			out = append(out, *f)
		}
	}
	return out
}
