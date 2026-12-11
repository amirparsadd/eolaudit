package scan

import (
	"os"
	"regexp"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
)

var (
	reqPinRe     = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9_.-]*)\s*(\[[^\]]*\])?\s*(==|~=)\s*([0-9][^;\s]*)`)
	requiresPyRe = regexp.MustCompile(`(?m)^\s*requires-python\s*=\s*"([^"]+)"`)
	minPythonRe  = regexp.MustCompile(`(>=|==|~=)\s*v?(\d+(?:\.\d+)*)`)
	quotedStrRe  = regexp.MustCompile(`"([^"]+)"`)
	projNameRe   = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9_.-]*)\s*([<>=!~]=?)\s*([0-9][^,\s]*)`)
)

func requirementsDeps(path, rel string) []dep.Dep {
	var deps []dep.Dep
	for i, line := range readLines(path) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		if m := reqPinRe.FindStringSubmatch(line); m != nil {
			deps = append(deps, dep.Dep{Kind: dep.PyPackage, Name: m[1], Version: m[4], File: rel, Line: i + 1})
		}
	}
	return deps
}

// pyprojectDeps extracts requires-python and the [project] dependencies list
// (a minimal hand-rolled parse; dynamic lists are skipped).
func pyprojectDeps(path, rel string) []dep.Dep {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	var deps []dep.Dep

	if m := requiresPyRe.FindStringSubmatch(string(data)); m != nil {
		if v := minPythonRe.FindStringSubmatch(m[1]); v != nil {
			deps = append(deps, dep.Dep{Kind: dep.Python, Name: "python", Version: v[2], File: rel})
		}
	}

	inProject := false
	inDeps := false
	var spec strings.Builder
	flush := func() {
		if spec.Len() == 0 {
			return
		}
		if m := projNameRe.FindStringSubmatch(spec.String()); m != nil {
			deps = append(deps, dep.Dep{Kind: dep.PyPackage, Name: m[1], Version: m[3], File: rel})
		}
		spec.Reset()
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			flush()
			inDeps = false
			inProject = trimmed == "[project]"
			continue
		}
		if !inProject {
			continue
		}
		if strings.HasPrefix(trimmed, "dynamic") {
			continue
		}
		if strings.HasPrefix(trimmed, "dependencies") && strings.Contains(trimmed, "[") {
			inDeps = true
			inArray(trimmed, &spec)
			if strings.Contains(trimmed, "]") {
				flush()
				inDeps = false
			}
			continue
		}
		if inDeps {
			inArray(line, &spec)
			if strings.Contains(line, "]") {
				flush()
				inDeps = false
			}
		}
	}
	flush()
	return deps
}

func inArray(line string, spec *strings.Builder) {
	if m := quotedStrRe.FindAllStringSubmatch(line, -1); m != nil {
		for _, q := range m {
			spec.WriteString(q[1])
			spec.WriteString("\n")
		}
	}
}

func pythonVersionDeps(path, rel string) []dep.Dep {
	for _, line := range readLines(path) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "lts") {
			continue
		}
		return []dep.Dep{{Kind: dep.Python, Name: "python", Version: strings.TrimPrefix(line, "v"), File: rel}}
	}
	return nil
}

func nvmrcDeps(path, rel string) []dep.Dep {
	for _, line := range readLines(path) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "lts") {
			continue
		}
		return []dep.Dep{{Kind: dep.Node, Name: "node", Version: strings.TrimPrefix(line, "v"), File: rel}}
	}
	return nil
}
