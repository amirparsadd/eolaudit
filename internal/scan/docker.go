package scan

import (
	"os"
	"regexp"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"gopkg.in/yaml.v3"
)

var fromRe = regexp.MustCompile(`(?i)^FROM\s+([^\s]+)`)

func dockerfileDeps(path, rel string) []dep.Dep {
	var deps []dep.Dep
	for i, line := range readLines(path) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := fromRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ref := m[1]
		if strings.Contains(ref, "$") {
			continue // build-arg indirection: cannot resolve statically
		}
		repo, tag := splitRef(ref)
		deps = append(deps, dep.Dep{Kind: dep.Image, Name: repo, Version: tag, File: rel, Line: i + 1})
	}
	return deps
}

// splitRef splits an image reference into repo and tag, stripping the
// registry host and digest.
func splitRef(ref string) (repo, tag string) {
	if i := strings.Index(ref, "@"); i > 0 {
		ref = ref[:i]
	}
	rest := ref
	if i := strings.Index(rest, "/"); i > 0 && strings.ContainsAny(rest[:i], ".:") {
		rest = rest[i+1:] // registry.example.com/team/img or host:5000/team/img
	}
	if i := strings.LastIndex(rest, ":"); i > 0 {
		return rest[:i], rest[i+1:]
	}
	return rest, ""
}

func composeDeps(path, rel string) []dep.Dep {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var root yaml.Node
	if yaml.Unmarshal(data, &root) != nil {
		return nil
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil
	}
	var out []dep.Dep
	var walk func(n *yaml.Node, inServices bool)
	walk = func(n *yaml.Node, inServices bool) {
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				if k.Value == "services" {
					walk(v, true)
					continue
				}
				if inServices && k.Value == "image" && v.Kind == yaml.ScalarNode {
					repo, tag := splitRef(strings.TrimSpace(v.Value))
					if repo != "" {
						out = append(out, dep.Dep{Kind: dep.Image, Name: repo, Version: tag, File: rel, Line: k.Line})
					}
					continue
				}
				walk(v, inServices)
			}
		} else if n.Kind == yaml.SequenceNode {
			for _, c := range n.Content {
				walk(c, inServices)
			}
		}
	}
	walk(root.Content[0], false)
	return out
}
