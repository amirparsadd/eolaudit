// Package scan discovers dependency declarations in a repository tree and
// normalizes them into dep.Dep values.
package scan

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
)

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "target": true,
	".venv": true, "venv": true, "dist": true, "build": true, "__pycache__": true,
}

// Scan walks dir and returns every dependency declaration it understands.
func Scan(dir string) []dep.Dep {
	var deps []dep.Dep
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr != nil {
			rel = path
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		base := d.Name()
		switch {
		case isDockerfile(base):
			deps = append(deps, dockerfileDeps(path, rel)...)
		case isCompose(base):
			deps = append(deps, composeDeps(path, rel)...)
		case base == "package.json":
			deps = append(deps, packageJSONDeps(path, rel)...)
		case base == "package-lock.json":
			deps = append(deps, packageLockDeps(path, rel)...)
		case base == "go.mod":
			deps = append(deps, goModDeps(path, rel)...)
		case base == "Cargo.lock":
			deps = append(deps, cargoLockDeps(path, rel, false)...)
		case base == "rust-toolchain.toml" || base == "rust-toolchain":
			deps = append(deps, rustToolchainDeps(path, rel)...)
		case strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt"):
			deps = append(deps, requirementsDeps(path, rel)...)
		case base == "pyproject.toml":
			deps = append(deps, pyprojectDeps(path, rel)...)
		case base == "uv.lock":
			deps = append(deps, cargoLockDeps(path, rel, true)...)
		case base == ".python-version":
			deps = append(deps, pythonVersionDeps(path, rel)...)
		case base == ".nvmrc":
			deps = append(deps, nvmrcDeps(path, rel)...)
		case isWorkflow(path, base):
			deps = append(deps, workflowDeps(path, rel)...)
		}
		return nil
	})
	sort.Slice(deps, func(i, j int) bool {
		if deps[i].File != deps[j].File {
			return deps[i].File < deps[j].File
		}
		return deps[i].Line < deps[j].Line
	})
	return dedupe(deps)
}

// dedupe removes identical declarations (same file, line, name, version).
func dedupe(deps []dep.Dep) []dep.Dep {
	seen := make(map[dep.Dep]bool, len(deps))
	out := deps[:0]
	for _, d := range deps {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func isDockerfile(base string) bool {
	if strings.HasPrefix(base, "Dockerfile") {
		return true
	}
	return strings.HasSuffix(base, ".Dockerfile")
}

func isCompose(base string) bool {
	switch base {
	case "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml":
		return true
	}
	return false
}

func isWorkflow(path, base string) bool {
	if !strings.HasSuffix(base, ".yml") && !strings.HasSuffix(base, ".yaml") {
		return false
	}
	dir := filepath.Dir(filepath.Dir(path))
	return filepath.Base(dir) == ".github"
}

func readLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Split(string(data), "\n")
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
