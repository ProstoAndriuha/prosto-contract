// Package policy defines compatibility modes, severity overrides, and ignored paths.
package policy

import (
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"gopkg.in/yaml.v3"
)

// Mode controls baseline strictness when evaluating compatibility changes.
type Mode string

const (
	// ModeBackward treats breaking changes as errors and potential renames/deprecations as warnings.
	ModeBackward Mode = "backward"
	// ModeStrict upgrades warnings (such as possible renames) to errors.
	ModeStrict Mode = "strict"
	// ModeLenient downgrades non-structural schema tightening (constraints/additionalProperties) to warnings.
	ModeLenient Mode = "lenient"
)

// Policy configures rule evaluation and exit criteria.
type Policy struct {
	Mode        Mode              `yaml:"mode"`
	FailOn      string            `yaml:"fail_on"`
	Rules       map[string]string `yaml:"rules"`
	IgnorePaths []string          `yaml:"ignore_paths"`
}

// Default returns the standard backward-compatibility policy.
func Default() Policy {
	return Policy{
		Mode:   ModeBackward,
		FailOn: "error",
		Rules:  map[string]string{},
	}
}

// Load reads and validates a YAML policy file with size limits.
func Load(filePath string) (Policy, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return Policy{}, fmt.Errorf("open policy %q: %w", filePath, err)
	}
	defer f.Close()

	data, err := contract.ReadLimited(f, 1<<20)
	if err != nil {
		return Policy{}, fmt.Errorf("read policy %q: %w", filePath, err)
	}

	p := Default()
	if err := yaml.Unmarshal(data, &p); err != nil {
		return Policy{}, fmt.Errorf("parse policy %q: %w", filePath, err)
	}
	if p.Mode == "" {
		p.Mode = ModeBackward
	}
	if p.FailOn == "" {
		p.FailOn = "error"
	}
	if p.Rules == nil {
		p.Rules = map[string]string{}
	}
	if err := p.Validate(); err != nil {
		return Policy{}, fmt.Errorf("invalid policy %q: %w", filePath, err)
	}
	return p, nil
}

// Validate checks that policy fields contain supported values.
func (p Policy) Validate() error {
	switch p.Mode {
	case ModeBackward, ModeStrict, ModeLenient:
	default:
		return fmt.Errorf("unsupported mode %q (expected backward, strict, or lenient)", p.Mode)
	}

	switch strings.ToLower(p.FailOn) {
	case "error", "warning":
	default:
		return fmt.Errorf("unsupported fail_on %q (expected error or warning)", p.FailOn)
	}

	for id, sev := range p.Rules {
		switch strings.ToLower(strings.TrimSpace(sev)) {
		case "error", "warning", "info", "ignore":
		default:
			return fmt.Errorf("unsupported severity %q for rule %q", sev, id)
		}
	}
	return nil
}

// IsIgnoredPath reports whether a JSON Pointer matches any configured ignore_paths pattern.
func (p Policy) IsIgnoredPath(ptr string) bool {
	for _, pattern := range p.IgnorePaths {
		pat := strings.TrimSpace(pattern)
		if pat == "" {
			continue
		}
		if pat == ptr {
			return true
		}
		if strings.HasSuffix(pat, "/*") {
			prefix := strings.TrimSuffix(pat, "/*")
			if ptr == prefix || strings.HasPrefix(ptr, prefix+"/") {
				return true
			}
		}
		if matched, err := path.Match(pat, ptr); err == nil && matched {
			return true
		}
	}
	return false
}
