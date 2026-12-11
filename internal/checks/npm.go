package checks

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/limit"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

// exactPin reports whether an npm specifier pins one concrete version.
func exactPin(spec string) bool {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return false
	}
	if spec[0] == 'v' {
		spec = spec[1:]
	}
	return spec != "" && spec[0] >= '0' && spec[0] <= '9'
}

const defaultNpmRegistry = "https://registry.npmjs.org"

// NpmChecker reads the npm registry packument of every npm dependency and
// reports the maintainer's deprecation notice.
type NpmChecker struct {
	Limit    *limit.L
	Registry string
}

type packument struct {
	DistTags map[string]string `json:"dist-tags"`
	Versions map[string]struct {
		Deprecated string `json:"deprecated"`
	} `json:"versions"`
}

func (c *NpmChecker) Check(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	if c.Limit == nil {
		c.Limit = limit.New(10)
	}
	registry := c.Registry
	if registry == "" {
		registry = defaultNpmRegistry
	}
	var out []verdict.Finding
	for _, d := range deps {
		if d.Kind != dep.NPM {
			continue
		}
		if err := c.Limit.Wait(ctx); err != nil {
			return out
		}
		u := registry + "/" + url.PathEscape(d.Name)
		var doc packument
		status, err := getJSON(ctx, u, map[string]string{
			"Accept": "application/vnd.npm.install-v1+json",
		}, &doc)
		if err != nil || status == 404 {
			continue // soft-fail: private or unavailable package
		}
		if status != 200 {
			continue
		}
		want := d.Version
		if !exactPin(want) {
			if latest, has := doc.DistTags["latest"]; has {
				want = latest
			}
		}
		v, has := doc.Versions[want]
		if !has {
			continue
		}
		if msg := strings.TrimSpace(v.Deprecated); msg != "" {
			out = append(out, verdict.Finding{
				Dep: d, Verdict: verdict.VDeprecated, Severity: verdict.SevWarn,
				Message:  fmt.Sprintf("npm reports this version as deprecated: %s", truncate(msg, 200)),
				Evidence: "https://www.npmjs.com/package/" + d.Name,
			})
		}
	}
	return out
}
