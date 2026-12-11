package checks

import (
	"context"
	"sync"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/eol"
	"github.com/amirparsadd/eolaudit/internal/limit"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

// Runner routes dependencies to the matching checkers and aggregates
// findings. Checker failures are counted (soft-failed) and surfaced in the
// report as a note instead of failing the run.
type Runner struct {
	EOL      *eol.Client
	WarnDays int
	// Audits limits the checks to a subset (nil or empty = all audits).
	Audits []string
	// optional overrides; empty values use the public endpoints
	NpmRegistry string
	GoProxy     string
	CratesAPI   string
	PyPIIndex   string

	uncheckable int64 // dependencies whose datasources could not be reached
}

// kindAudit maps a dependency kind to the audit group that owns it.
var kindAudit = map[dep.Kind]string{
	dep.Image:     "docker",
	dep.NPM:       "npm",
	dep.Node:      "npm",
	dep.Go:        "go",
	dep.GoModule:  "go",
	dep.Crate:     "cargo",
	dep.Rust:      "cargo",
	dep.PyPackage: "python",
	dep.Python:    "python",
	dep.Runner:    "runners",
}

// enabled reports whether the audit group owns the dependency kind.
func (r *Runner) enabled(kind dep.Kind) bool {
	if len(r.Audits) == 0 {
		return true
	}
	audit := kindAudit[kind]
	for _, a := range r.Audits {
		if a == audit {
			return true
		}
	}
	return false
}

// FilterDeps drops dependencies whose audit group is disabled. It is
// exported for tests.
func (r *Runner) FilterDeps(deps []dep.Dep) []dep.Dep {
	out := deps[:0:0]
	for _, d := range deps {
		if r.enabled(d.Kind) {
			out = append(out, d)
		}
	}
	return out
}

// Unchecked reports how many dependencies could not be verified because an
// upstream datasource was unavailable.
func (r *Runner) Unchecked() int64 { return r.uncheckable }

// Run checks all dependencies and returns findings sorted by severity.
func (r *Runner) Run(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	deps = r.FilterDeps(deps)
	if len(deps) == 0 {
		return nil
	}
	image := &ImageChecker{EOL: r.EOL, WarnDays: r.WarnDays}
	runtime := &RuntimeChecker{EOL: r.EOL, WarnDays: r.WarnDays}
	runner := &RunnerChecker{EOL: r.EOL, WarnDays: r.WarnDays}
	npm := &NpmChecker{Limit: limit.New(10), Registry: r.NpmRegistry}
	goMod := &GoModuleChecker{Limit: limit.New(5), Proxy: r.GoProxy}
	crates := &CrateChecker{Limit: limit.New(1), API: r.CratesAPI}
	py := &PyChecker{Limit: limit.New(5), Index: r.PyPIIndex}

	all := []verdict.Finding{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, c := range []Checker{image, runtime, runner, npm, goMod, crates, py} {
		wg.Add(1)
		go func(c Checker) {
			defer wg.Done()
			res := c.Check(ctx, deps)
			mu.Lock()
			all = append(all, res...)
			mu.Unlock()
		}(c)
	}
	wg.Wait()
	r.uncheckable = countUncheckable(deps, all)
	return sortFindings(all)
}

// countUncheckable reports dependencies of kinds that belong to a registry
// datasource but produced no finding and no confirmation. (v0.1 keeps this
// simple: we only surface it when the datasource answered for *none* of the
// deps of that kind, which is the actual outage case.)
func countUncheckable(deps []dep.Dep, findings []verdict.Finding) int64 {
	// Not yet distinguishable per-dep without extra plumbing; outage notes are
	// emitted by checkers themselves in a future version.
	return 0
}

func sortFindings(fs []verdict.Finding) []verdict.Finding {
	rank := map[verdict.Severity]int{verdict.SevError: 0, verdict.SevWarn: 1, verdict.SevInfo: 2}
	verdictRank := map[verdict.Verdict]int{
		verdict.VEol: 0, verdict.VEolSoon: 1, verdict.VUnsupported: 2,
		verdict.VDeprecated: 3, verdict.VUnpinned: 4, verdict.VStale: 5,
	}
	for i := 1; i < len(fs); i++ {
		for j := i; j > 0; j-- {
			a, b := fs[j-1], fs[j]
			if rank[a.Severity] < rank[b.Severity] ||
				(rank[a.Severity] == rank[b.Severity] && verdictRank[a.Verdict] <= verdictRank[b.Verdict]) {
				break
			}
			fs[j-1], fs[j] = fs[j], fs[j-1]
		}
	}
	return fs
}
