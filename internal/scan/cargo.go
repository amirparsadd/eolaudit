package scan

import (
	"os"
	"regexp"
	"strings"

	"github.com/amirparsadd/eolaudit/internal/dep"
)

var (
	lockSectionRe = regexp.MustCompile(`^\s*\[\[package\]\]`)
	lockKeyRe     = regexp.MustCompile(`^\s*([a-z_]+)\s*=\s*"(.*)"\s*$`)
	channelRe     = regexp.MustCompile(`(?im)^\s*channel\s*=\s*"([^"]+)"`)
)

type lockEntry struct {
	name    string
	version string
	source  string
}

// cargoLockDeps parses Cargo.lock (and uv.lock when uv is set): a sequence of
// [[package]] stanzas with name/version/source keys. uvLock skips the root
// virtual package.
func cargoLockDeps(path, rel string, uvLock bool) []dep.Dep {
	lines := readLines(path)
	var deps []dep.Dep
	var cur *lockEntry
	flush := func() {
		if cur == nil {
			return
		}
		if uvLock {
			// root project has a virtual source; skip it
			if cur.source == "" || strings.Contains(cur.source, "virtual") || strings.Contains(cur.source, "editable") {
				cur = nil
				return
			}
		} else {
			if cur.source == "" {
				cur = nil // Cargo.lock root package has no source
				return
			}
		}
		if cur.name != "" && cur.version != "" {
			deps = append(deps, dep.Dep{Kind: dep.Crate, Name: cur.name, Version: cur.version, File: rel})
		}
		cur = nil
	}
	for _, line := range lines {
		if lockSectionRe.MatchString(line) {
			flush()
			cur = &lockEntry{}
			continue
		}
		if cur == nil {
			continue
		}
		if m := lockKeyRe.FindStringSubmatch(line); m != nil {
			switch m[1] {
			case "name":
				cur.name = m[2]
			case "version":
				cur.version = m[2]
			case "source":
				cur.source = m[2]
			}
		}
	}
	flush()
	return deps
}

func rustToolchainDeps(path, rel string) []dep.Dep {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	text := string(data)
	if strings.HasSuffix(path, ".toml") {
		if m := channelRe.FindStringSubmatch(text); m != nil {
			return toolchainDep(m[1], rel)
		}
		return nil
	}
	// plain rust-toolchain file: the version on the first line
	first := strings.TrimSpace(strings.SplitN(text, "\n", 2)[0])
	return toolchainDep(first, rel)
}

func toolchainDep(channel, rel string) []dep.Dep {
	channel = strings.TrimPrefix(channel, "rust")
	if channel == "" || channel == "stable" || channel == "beta" || channel == "nightly" {
		return nil
	}
	return []dep.Dep{{Kind: dep.Rust, Name: "rust", Version: channel, File: rel}}
}
