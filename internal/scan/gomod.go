package scan

import (
	"regexp"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
)

var (
	goDirectiveRe  = regexp.MustCompile(`(?i)^go\s+(\d[^ \t]*)`)
	toolchainRe    = regexp.MustCompile(`(?i)^toolchain\s+go(\d[^ \t]*)`)
	requireOneRe   = regexp.MustCompile(`(?i)^require\s+([A-Za-z0-9._/-]+)\s+(v\S+)`)
	requireEntryRe = regexp.MustCompile(`^\s*([A-Za-z0-9._/-]+)\s+(v\d[^ \t]*)`)
)

// goModDeps extracts the go/toolchain directives and direct requires.
func goModDeps(path, rel string) []dep.Dep {
	var deps []dep.Dep
	inBlock := false
	for i, raw := range readLines(path) {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.Contains(line, "=>") {
			continue // replace directive
		}
		if m := goDirectiveRe.FindStringSubmatch(line); m != nil {
			deps = append(deps, dep.Dep{Kind: dep.Go, Name: "go", Version: m[1], File: rel, Line: i + 1})
			continue
		}
		if m := toolchainRe.FindStringSubmatch(line); m != nil {
			deps = append(deps, dep.Dep{Kind: dep.Go, Name: "toolchain", Version: m[1], File: rel, Line: i + 1})
			continue
		}
		if strings.HasPrefix(line, "require (") {
			inBlock = true
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			if m := requireEntryRe.FindStringSubmatch(line); m != nil && !strings.Contains(line, "// indirect") {
				deps = append(deps, dep.Dep{Kind: dep.GoModule, Name: m[1], Version: m[2], File: rel, Line: i + 1})
			}
			continue
		}
		if m := requireOneRe.FindStringSubmatch(line); m != nil && !strings.Contains(line, "// indirect") {
			deps = append(deps, dep.Dep{Kind: dep.GoModule, Name: m[1], Version: m[2], File: rel, Line: i + 1})
		}
	}
	return deps
}
