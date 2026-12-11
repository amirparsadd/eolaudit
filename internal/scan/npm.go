package scan

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
)

type packageJSON struct {
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}

func packageJSONDeps(path, rel string) []dep.Dep {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var pkg packageJSON
	if json.Unmarshal(data, &pkg) != nil {
		return nil
	}
	var deps []dep.Dep
	for _, m := range []map[string]string{pkg.Dependencies, pkg.DevDependencies, pkg.OptionalDependencies} {
		for name, spec := range m {
			deps = append(deps, dep.Dep{Kind: dep.NPM, Name: name, Version: spec, File: rel})
		}
	}
	return deps
}

type lockPackage struct {
	Version string `json:"version"`
}

type lockFile struct {
	LockfileVersion int                    `json:"lockfileVersion"`
	Packages        map[string]lockPackage `json:"packages"`
	Dependencies    map[string]struct {
		Version string `json:"version"`
	} `json:"dependencies"`
}

func packageLockDeps(path, rel string) []dep.Dep {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lf lockFile
	if json.Unmarshal(data, &lf) != nil {
		return nil
	}
	var deps []dep.Dep
	if len(lf.Packages) > 0 {
		for key, p := range lf.Packages {
			if key == "" || p.Version == "" {
				continue
			}
			// key looks like "node_modules/lodash" or "node_modules/@scope/pkg";
			// nested entries repeat the "node_modules/" prefix.
			name := key
			if i := strings.LastIndex(key, "node_modules/"); i >= 0 {
				name = key[i+len("node_modules/"):]
			}
			deps = append(deps, dep.Dep{Kind: dep.NPM, Name: name, Version: p.Version, File: rel})
		}
	} else {
		for name, p := range lf.Dependencies {
			if p.Version == "" {
				continue
			}
			deps = append(deps, dep.Dep{Kind: dep.NPM, Name: name, Version: p.Version, File: rel})
		}
	}
	return deps
}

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
