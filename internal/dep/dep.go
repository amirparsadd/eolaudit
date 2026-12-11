// Package dep defines the normalized dependency type every scanner and
// datasource works with.
package dep

// Kind identifies what a dependency is, so datasources can route it.
type Kind string

const (
	Image     Kind = "image"      // docker base or service image (repo + tag)
	NPM       Kind = "npm"        // npm package (Version holds the specifier)
	Go        Kind = "go"         // go toolchain directive or .nvmrc-style pin
	Node      Kind = "node"       // node runtime pin (.nvmrc)
	GoModule  Kind = "go-module"  // Go module path (Version may be empty)
	Crate     Kind = "crate"      // pinned Rust crate
	Rust      Kind = "rust"       // rustc toolchain pin
	Python    Kind = "python"     // python runtime pin
	PyPackage Kind = "py-package" // pinned python distribution
	Runner    Kind = "runner"     // GitHub Actions runner label
)

// Dep is one declared dependency found in the repository.
type Dep struct {
	Kind    Kind
	Name    string // image repo, package name, module path, label…
	Version string // tag, pin, specifier, or runtime version ("" = floating)
	File    string // repo-relative file the dependency was declared in
	Line    int    // 1-based line, 0 when the file has no per-dep lines
}

// String renders name[@version].
func (d Dep) String() string {
	if d.Version == "" {
		return d.Name
	}
	return d.Name + "@" + d.Version
}
