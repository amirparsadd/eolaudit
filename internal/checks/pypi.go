package checks

import (
	"context"
	"fmt"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/limit"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

const defaultCratesAPI = "https://crates.io/api/v1"

// userAgent satisfies the crates.io data-access policy.
const userAgent = "eolaudit (+https://github.com/amirparsadd/eolaudit)"

// CrateChecker reports yanked (pulled) versions pinned in Cargo.lock.
type CrateChecker struct {
	Limit *limit.L
	API   string
}

type crateVersionResp struct {
	Version struct {
		Yanked      bool   `json:"yanked"`
		YankMessage string `json:"yank_message"`
	} `json:"version"`
}

func (c *CrateChecker) Check(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	if c.Limit == nil {
		c.Limit = limit.New(1) // crates.io etiquette: max 1 req/s
	}
	api := c.API
	if api == "" {
		api = defaultCratesAPI
	}
	var out []verdict.Finding
	for _, d := range deps {
		if d.Kind != dep.Crate {
			continue
		}
		if err := c.Limit.Wait(ctx); err != nil {
			return out
		}
		var resp crateVersionResp
		status, err := getJSON(ctx, api+"/crates/"+d.Name+"/"+d.Version, map[string]string{
			"User-Agent": userAgent,
		}, &resp)
		if err != nil || (status != 200 && status != 404) {
			continue
		}
		if !resp.Version.Yanked {
			continue
		}
		msg := "this version was yanked (removed) from crates.io and can no longer be resolved"
		if resp.Version.YankMessage != "" {
			msg += ": " + truncate(resp.Version.YankMessage, 200)
		}
		out = append(out, verdict.Finding{
			Dep: d, Verdict: verdict.VUnsupported, Severity: verdict.SevWarn,
			Message:  msg,
			Evidence: "https://crates.io/crates/" + d.Name + "/" + d.Version,
		})
	}
	return out
}

// PyChecker checks python packages against PyPI project status markers
// (PEP 792) with the legacy "Development Status :: 7 - Inactive" classifier
// as a fallback.
type PyChecker struct {
	Limit *limit.L
	Index string
}

type simpleIndex struct {
	ProjectStatus *struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"project-status"`
}

type pypiJSON struct {
	Info struct {
		Classifiers []string `json:"classifiers"`
	} `json:"info"`
}

func (c *PyChecker) Check(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	if c.Limit == nil {
		c.Limit = limit.New(5)
	}
	index := c.Index
	if index == "" {
		index = "https://pypi.org"
	}
	var out []verdict.Finding
	for _, d := range deps {
		if d.Kind != dep.PyPackage {
			continue
		}
		if err := c.Limit.Wait(ctx); err != nil {
			return out
		}
		var idx simpleIndex
		_, err := getJSON(ctx, index+"/simple/"+d.Name+"/", map[string]string{
			"Accept": "application/vnd.pypi.simple.v1+json",
		}, &idx)
		if err != nil {
			continue
		}
		if idx.ProjectStatus != nil && idx.ProjectStatus.Status != "" && idx.ProjectStatus.Status != "active" {
			out = append(out, statusFinding(d, idx.ProjectStatus.Status, idx.ProjectStatus.Reason))
			continue
		}
		// no PEP 792 marker: fall back to the legacy classifier
		if err := c.Limit.Wait(ctx); err != nil {
			return out
		}
		var legacy pypiJSON
		if _, err := getJSON(ctx, index+"/pypi/"+d.Name+"/json", nil, &legacy); err != nil {
			continue
		}
		for _, cl := range legacy.Info.Classifiers {
			if cl == "Development Status :: 7 - Inactive" {
				out = append(out, verdict.Finding{
					Dep: d, Verdict: verdict.VDeprecated, Severity: verdict.SevWarn,
					Message:  fmt.Sprintf("PyPI classifies %s as inactive (Development Status 7)", d.Name),
					Evidence: "https://pypi.org/project/" + d.Name + "/",
				})
				break
			}
		}
	}
	return out
}

func statusFinding(d dep.Dep, status, reason string) verdict.Finding {
	f := verdict.Finding{
		Dep:      d,
		Message:  fmt.Sprintf("PyPI marks %s as %q", d.Name, status),
		Evidence: "https://pypi.org/project/" + d.Name + "/",
	}
	switch status {
	case "deprecated":
		f.Verdict = verdict.VDeprecated
		f.Severity = verdict.SevWarn
	case "archived", "quarantined":
		f.Verdict = verdict.VUnsupported
		f.Severity = verdict.SevWarn
	default:
		f.Verdict = verdict.VStale
		f.Severity = verdict.SevInfo
	}
	if reason != "" {
		f.Message += ": " + truncate(reason, 200)
	}
	return f
}
