package checks

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"github.com/amirparsadd/eolaudit/internal/limit"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

const defaultGoProxy = "https://proxy.golang.org"

// GoModuleChecker asks the Go module proxy for deprecation notices of the
// latest release of every required module (the same mechanism
// `go list -m -u` uses, over plain HTTP).
type GoModuleChecker struct {
	Limit *limit.L
	Proxy string
}

type proxyLatest struct {
	Version string `json:"Version"`
}

var deprecatedRe = regexp.MustCompile(`(?m)^\s*//\s*Deprecated:\s*(.*)$`)

func (c *GoModuleChecker) Check(ctx context.Context, deps []dep.Dep) []verdict.Finding {
	if c.Limit == nil {
		c.Limit = limit.New(5)
	}
	proxy := c.Proxy
	if proxy == "" {
		proxy = defaultGoProxy
	}
	var out []verdict.Finding
	for _, d := range deps {
		if d.Kind != dep.GoModule {
			continue
		}
		if err := c.Limit.Wait(ctx); err != nil {
			return out
		}
		var latest proxyLatest
		_, err := getJSON(ctx, proxyURL(proxy, d.Name, "@latest"), nil, &latest)
		if err != nil || latest.Version == "" {
			continue
		}
		if err := c.Limit.Wait(ctx); err != nil {
			return out
		}
		body := getText(ctx, proxyURL(proxy, d.Name, "@v/"+latest.Version+".mod"), nil)
		if body == "" {
			continue
		}
		if m := deprecatedRe.FindStringSubmatch(body); m != nil && strings.TrimSpace(m[1]) != "" {
			out = append(out, verdict.Finding{
				Dep: d, Verdict: verdict.VDeprecated, Severity: verdict.SevWarn,
				Message:  fmt.Sprintf("Go module %s is deprecated: %s", d.Name, truncate(strings.TrimSpace(m[1]), 200)),
				Evidence: "in " + d.Name + "@" + latest.Version,
			})
		}
	}
	return out
}

func proxyURL(proxy, module, suffix string) string {
	return proxy + "/" + escapeModule(module) + "/" + suffix
}

// escapeModule escapes uppercase letters the way the module proxy requires
// (github.com/Azure/x → github.com/!azure/x).
func escapeModule(p string) string {
	var b strings.Builder
	for _, r := range p {
		if unicode.IsUpper(r) {
			b.WriteRune('!')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
