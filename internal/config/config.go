// Package config loads the optional .eolaudit.yml configuration file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Issue controls the report issue behaviour.
type Issue struct {
	Title        string `yaml:"title"`
	Label        string `yaml:"label"`
	CloseOnClean *bool  `yaml:"close-on-clean"`
}

// Config mirrors the flags and the .eolaudit.yml file. Pointer fields
// distinguish "unset" from a zero value.
type Config struct {
	WarnDays     *int     `yaml:"warn-days"`
	FailOn       string   `yaml:"fail-on"` // error | warn | info
	Audits       []string `yaml:"audits"`  // subset of ValidAudits; empty = all
	Ignore       []Ignore `yaml:"ignore"`
	Issue        Issue    `yaml:"issue"`
	EndoflifeAPI string   `yaml:"endoflife-api"`
	NoIssue      *bool    `yaml:"no-issue"`
}

// ValidAudits lists the audit groups a config can enable selectively.
var ValidAudits = []string{"docker", "npm", "go", "cargo", "python", "runners"}

// NormalizeAudits validates and lowercases the audit list. An empty list
// means "all audits".
func NormalizeAudits(audits []string) ([]string, error) {
	if len(audits) == 0 {
		return nil, nil
	}
	valid := make(map[string]bool, len(ValidAudits))
	for _, a := range ValidAudits {
		valid[a] = true
	}
	out := make([]string, 0, len(audits))
	for _, a := range audits {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" {
			continue
		}
		if !valid[a] {
			return nil, fmt.Errorf("unknown audit %q (choose from %s)", a, strings.Join(ValidAudits, ", "))
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// Ignore mirrors verdict.Ignore for YAML decoding.
type Ignore struct {
	Name    string `yaml:"name"`
	Path    string `yaml:"path"`
	Verdict string `yaml:"verdict"`
}

var names = []string{".eolaudit.yaml", ".eolaudit.yml"}

// Load reads explicit if non-empty, otherwise looks for .eolaudit.yaml or
// .eolaudit.yml in dir. It returns the config and the path it came from
// ("" when no file was found).
func Load(dir, explicit string) (Config, string, error) {
	var candidates []string
	if explicit != "" {
		candidates = []string{explicit}
	} else {
		for _, n := range names {
			candidates = append(candidates, filepath.Join(dir, n))
		}
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			if explicit != "" {
				return Config{}, "", err
			}
			continue
		}
		if err != nil {
			return Config{}, "", err
		}
		var cfg Config
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return Config{}, "", fmt.Errorf("%s: %w", p, err)
		}
		return cfg, p, nil
	}
	return Config{}, "", nil
}
