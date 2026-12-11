package scan

import (
	"os"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
	"gopkg.in/yaml.v3"
)

type workflowJobs struct {
	Jobs map[string]struct {
		RunsOn any `yaml:"runs-on"`
	} `yaml:"jobs"`
}

func workflowDeps(path, rel string) []dep.Dep {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var wf workflowJobs
	if yaml.Unmarshal(data, &wf) != nil {
		return nil
	}
	var deps []dep.Dep
	for _, job := range wf.Jobs {
		deps = append(deps, runnerDeps(job.RunsOn, rel)...)
	}
	return deps
}

func runnerDeps(v any, rel string) []dep.Dep {
	switch t := v.(type) {
	case string:
		var out []dep.Dep
		for _, label := range strings.Split(t, ",") {
			label = strings.TrimSpace(label)
			if label == "" || strings.Contains(label, "${{") || strings.EqualFold(label, "self-hosted") ||
				strings.HasSuffix(label, "-latest") {
				continue
			}
			out = append(out, dep.Dep{Kind: dep.Runner, Name: label, File: rel})
		}
		return out
	case []any:
		var out []dep.Dep
		for _, item := range t {
			if s, ok := item.(string); ok {
				out = append(out, runnerDeps(s, rel)...)
			}
		}
		return out
	}
	return nil
}
