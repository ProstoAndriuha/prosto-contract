// Package envadapter parses .env files into normalized contract samples.
package envadapter

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// Adapter implements contract.Adapter for environment variable samples.
type Adapter struct{}

// New creates an environment variable adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "env" }

// Kind returns the sample kind for environment files.
func (a *Adapter) Kind() contract.Kind { return contract.KindSample }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".env"} }

var keyPattern = regexp.MustCompile(`^(?:export[ \t]+)?([A-Za-z_][A-Za-z0-9_]*)$`)

// Parse treats every value as a string and retains only its hash.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}

	root := &contract.Node{
		Path:       "/",
		Types:      []contract.ValueType{contract.TypeObject},
		Properties: make(map[string]*contract.Node),
	}
	nodes, lineNo := 1, 0
	for line := range bytes.Lines(data) {
		lineNo++
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		if limits.MaxDepth < 2 {
			return nil, fmt.Errorf("env nesting depth exceeds limit of %d", limits.MaxDepth)
		}
		nodes++
		if nodes > limits.MaxNodes {
			return nil, fmt.Errorf("env node count exceeds limit of %d", limits.MaxNodes)
		}

		key, raw, ok := bytes.Cut(line, []byte("="))
		match := keyPattern.FindSubmatch(bytes.TrimSpace(key))
		if !ok || match == nil {
			return nil, fmt.Errorf("parse env: invalid assignment on line %d", lineNo)
		}
		value, ok := parseValue(string(raw))
		if !ok {
			return nil, fmt.Errorf("parse env: invalid quoted value on line %d", lineNo)
		}

		// Copy just the key so the document cannot retain the input buffer.
		name := string(match[1])
		root.Properties[name] = &contract.Node{
			Path:      contract.JoinPointer(root.Path, name),
			Name:      name,
			Types:     []contract.ValueType{contract.TypeString},
			ValueHash: contract.HashScalar(contract.TypeString, value),
		}
	}
	return &contract.Document{Format: a.Name(), Kind: a.Kind(), Root: root}, nil
}

// Double quotes allow common escapes. Single-quoted values are literal.
var unescape = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n", `\r`, "\r", `\t`, "\t")

func parseValue(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", true
	}
	quote := value[0]
	if quote != '"' && quote != '\'' {
		// Preserve embedded hashes, e.g. URL fragments.
		for i := range raw {
			if raw[i] == '#' && i > 0 && (raw[i-1] == ' ' || raw[i-1] == '\t') {
				return strings.TrimSpace(raw[:i]), true
			}
		}
		return value, true
	}

	for i := 1; i < len(value); i++ {
		if quote == '"' && value[i] == '\\' {
			i++
			continue
		}
		if value[i] == quote {
			tail := strings.TrimSpace(value[i+1:])
			if tail != "" && !strings.HasPrefix(tail, "#") {
				return "", false
			}
			inner := value[1:i]
			if quote == '"' {
				inner = unescape.Replace(inner)
			}
			return inner, true
		}
	}
	return "", false
}
