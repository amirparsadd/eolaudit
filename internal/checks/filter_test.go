package checks

import (
	"testing"

	"github.com/amirparsadd/eolaudit/internal/dep"
)

func TestFilterDeps(t *testing.T) {
	deps := []dep.Dep{
		{Kind: dep.Image, Name: "postgres", Version: "12"},
		{Kind: dep.NPM, Name: "lodash", Version: "4.17.21"},
		{Kind: dep.Go, Name: "go", Version: "1.21"},
		{Kind: dep.GoModule, Name: "github.com/foo/bar", Version: "v1.0.0"},
		{Kind: dep.Crate, Name: "serde", Version: "1.0.200"},
		{Kind: dep.PyPackage, Name: "flask", Version: "3.0.0"},
		{Kind: dep.Python, Name: "python", Version: "3.11"},
		{Kind: dep.Runner, Name: "ubuntu-20.04"},
	}

	all := &Runner{}
	if got := len(all.FilterDeps(deps)); got != len(deps) {
		t.Errorf("no audits configured: got %d of %d", got, len(deps))
	}

	dockerOnly := &Runner{Audits: []string{"docker"}}
	got := dockerOnly.FilterDeps(deps)
	if len(got) != 1 || got[0].Kind != dep.Image {
		t.Errorf("docker only = %+v", got)
	}

	goAndPython := &Runner{Audits: []string{"go", "python"}}
	got = goAndPython.FilterDeps(deps)
	kinds := map[dep.Kind]bool{}
	for _, d := range got {
		kinds[d.Kind] = true
	}
	if len(got) != 4 || !kinds[dep.Go] || !kinds[dep.GoModule] || !kinds[dep.PyPackage] || !kinds[dep.Python] {
		t.Errorf("go+python = %+v", got)
	}

	runnersOnly := &Runner{Audits: []string{"runners"}}
	got = runnersOnly.FilterDeps(deps)
	if len(got) != 1 || got[0].Kind != dep.Runner {
		t.Errorf("runners only = %+v", got)
	}
}
