package scan

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScan(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Dockerfile", "FROM postgres:12-alpine AS db\nFROM node:20\n")
	write(t, dir, "docker-compose.yml", "services:\n  web:\n    image: nginx:1.25\n  api:\n    build: .\n")
	write(t, dir, "package.json", `{"dependencies":{"lodash":"^4.0.0"},"devDependencies":{"jest":"29.7.0"}}`)
	write(t, dir, "package-lock.json", `{"lockfileVersion":3,"packages":{"":{"version":"1.0.0"},"node_modules/lodash":{"version":"4.17.21"},"node_modules/jest":{"version":"29.7.0"}}}`)
	write(t, dir, "go.mod", `module example.com/m

go 1.21

require (
	github.com/foo/bar v1.2.3
	golang.org/x/tools v0.1.0 // indirect
)
`)
	write(t, dir, "Cargo.lock", `[[package]]
name = "root"
version = "0.1.0"

[[package]]
name = "serde"
version = "1.0.200"
source = "registry+https://github.com/rust-lang/crates.io-index"
`)
	write(t, dir, "rust-toolchain.toml", "[toolchain]\nchannel = \"1.75.0\"\n")
	write(t, dir, "requirements.txt", "flask==3.0.0\n# comment\nrequests>=2.0\n-r other.txt\n")
	write(t, dir, "pyproject.toml", "[project]\nname = \"x\"\nrequires-python = \">=3.9\"\ndependencies = [\n  \"django==4.2.*\",\n  \"celery>=5.0\",\n]\n")
	write(t, dir, ".python-version", "3.11.2\n")
	write(t, dir, ".nvmrc", "v18.16.0\n")
	write(t, dir, ".github/workflows/ci.yml", "jobs:\n  build:\n    runs-on: ubuntu-20.04\n  test:\n    runs-on: [ubuntu-latest, self-hosted]\n")
	write(t, dir, "node_modules/lodash/package.json", "{}")

	got := map[string]bool{}
	for _, d := range Scan(dir) {
		got[string(d.Kind)+"/"+d.String()] = true
	}
	want := []string{
		"image/postgres@12-alpine", "image/node@20", "image/nginx@1.25",
		"npm/lodash@^4.0.0", "npm/jest@29.7.0",
		"npm/lodash@4.17.21",
		"go/go@1.21", "go-module/github.com/foo/bar@v1.2.3",
		"crate/serde@1.0.200",
		"rust/rust@1.75.0",
		"py-package/flask@3.0.0",
		"py-package/django@4.2.*",
		"python/python@3.9", "python/python@3.11.2",
		"node/node@18.16.0",
		"runner/ubuntu-20.04",
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing %s (got %v)", w, got)
		}
	}
	if got["image/postgres@12"] || got["npm/requests@"] || got["crate/root@0.1.0"] {
		t.Errorf("unexpected extra findings (got %v)", got)
	}
	if got["go-module/golang.org/x/tools@v0.1.0"] {
		t.Errorf("indirect requires must be skipped")
	}
	if got["runner/ubuntu-latest"] || got["runner/self-hosted"] {
		t.Errorf("floating/self-hosted runner labels must be skipped (got %v)", got)
	}
}

func TestSplitRef(t *testing.T) {
	cases := map[string][2]string{
		"postgres:12-alpine":            {"postgres", "12-alpine"},
		"library/postgres:16":           {"library/postgres", "16"},
		"ghcr.io/team/img:v1":           {"team/img", "v1"},
		"registry:5000/team/img:latest": {"team/img", "latest"},
		"nginx":                         {"nginx", ""},
		"img@sha256:abc":                {"img", ""},
	}
	for ref, want := range cases {
		repo, tag := splitRef(ref)
		if repo != want[0] || tag != want[1] {
			t.Errorf("splitRef(%q) = %q,%q want %q,%q", ref, repo, tag, want[0], want[1])
		}
	}
}

func TestExactPin(t *testing.T) {
	for spec, want := range map[string]bool{
		"1.2.3": true, "v1.2.3": true, "^1.2.3": false, ">=1.0": false, "latest": false, "": false,
	} {
		if got := exactPin(spec); got != want {
			t.Errorf("exactPin(%q) = %v", spec, got)
		}
	}
}
