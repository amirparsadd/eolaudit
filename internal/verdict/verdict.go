// Package verdict models findings (one dependency, one problem) and turns raw
// datasource answers into severities, applying ignore rules.
package verdict

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/eol"
)

// Severity of a finding.
type Severity string

const (
	SevError Severity = "error"
	SevWarn  Severity = "warn"
	SevInfo  Severity = "info"
)

// Verdict names the kind of problem.
type Verdict string

const (
	VEol         Verdict = "eol"         // past end-of-life
	VEolSoon     Verdict = "eol-soon"    // EOL within the warn window
	VDeprecated  Verdict = "deprecated"  // maintainer marked deprecated
	VUnsupported Verdict = "unsupported" // yanked / archived / unlisted
	VUnpinned    Verdict = "unpinned"    // floating tag
	VStale       Verdict = "stale"       // heuristic: no releases for a long time
)

// Finding is one problem with one dependency.
type Finding struct {
	dep.Dep
	Verdict  Verdict
	Severity Severity
	Message  string
	Evidence string // citation: date, message or URL
}

// EOLFinding builds a finding for an endoflife.date result. It returns nil
// when the release is neither past EOL nor inside the warn window.
func EOLFinding(d dep.Dep, life *eol.Life, warnDays int, now time.Time) *Finding {
	if life == nil || life.EOL.IsZero() {
		return nil
	}
	label := displayName(life.Product) + " " + life.Cycle
	if life.EOL.Before(now) {
		f := &Finding{Dep: d, Verdict: VEol, Severity: SevError, Evidence: life.EOL.Format("2006-01-02")}
		if life.EOL.Year() == 1970 {
			f.Message = fmt.Sprintf("%s is end-of-life (no date published)", label)
		} else {
			f.Message = fmt.Sprintf("%s reached end-of-life on %s", label, life.EOL.Format("2006-01-02"))
		}
		return f
	}
	if life.EOL.Before(now.AddDate(0, 0, warnDays)) {
		return &Finding{
			Dep: d, Verdict: VEolSoon, Severity: SevWarn,
			Message:  fmt.Sprintf("%s reaches end-of-life on %s", label, life.EOL.Format("2006-01-02")),
			Evidence: life.EOL.Format("2006-01-02"),
		}
	}
	return nil
}

// displayName renders a product slug readably.
func displayName(product string) string {
	if n, ok := displayNames[product]; ok {
		return n
	}
	return strings.ToUpper(product[:1]) + product[1:]
}

var displayNames = map[string]string{
	"postgresql": "PostgreSQL", "nodejs": "Node.js", "mongodb": "MongoDB",
	"github-actions-runner-images": "GitHub Actions runner", "almalinux": "AlmaLinux",
	"ubuntu": "Ubuntu", "alpine": "Alpine", "debian": "Debian",
}

// Ignore is one suppression rule from the config; empty fields match all.
type Ignore struct {
	Name    string `yaml:"name"`
	Path    string `yaml:"path"`
	Verdict string `yaml:"verdict"`
}

// Matches reports whether the rule suppresses the finding.
func (ig Ignore) Matches(f Finding) bool {
	if ig.Name != "" && !globMatch(ig.Name, f.Name) {
		return false
	}
	if ig.Path != "" && !globMatch(ig.Path, f.File) {
		return false
	}
	if ig.Verdict != "" && !strings.EqualFold(ig.Verdict, string(f.Verdict)) {
		return false
	}
	return ig.Name != "" || ig.Path != "" || ig.Verdict != ""
}

// globMatch is a case-insensitive filepath.Match.
func globMatch(pattern, s string) bool {
	ok, err := filepath.Match(strings.ToLower(pattern), strings.ToLower(s))
	return err == nil && ok
}

// Apply filters findings through the ignore rules.
func Apply(findings []Finding, ignores []Ignore) []Finding {
	out := findings[:0]
	for _, f := range findings {
		skip := false
		for _, ig := range ignores {
			if ig.Matches(f) {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, f)
		}
	}
	return out
}
