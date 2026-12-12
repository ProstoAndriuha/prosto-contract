package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
)

// Adapter parses a specific contract or data format into a normalized Document.
type Adapter interface {
	Name() string
	Kind() Kind
	Extensions() []string
	Parse(r io.Reader, limits ParseLimits) (*Document, error)
}

// Registry stores available adapters and resolves them by name or file metadata.
type Registry struct {
	adapters map[string]Adapter
}

// NewRegistry creates an empty Adapter registry.
func NewRegistry() *Registry {
	return &Registry{
		adapters: make(map[string]Adapter),
	}
}

// Register adds an adapter to the registry, rejecting duplicates or invalid names.
func (r *Registry) Register(a Adapter) error {
	if a == nil {
		return errors.New("cannot register nil adapter")
	}
	name := strings.ToLower(strings.TrimSpace(a.Name()))
	if name == "" {
		return errors.New("adapter name must not be empty")
	}
	if _, exists := r.adapters[name]; exists {
		return fmt.Errorf("adapter %q is already registered", name)
	}
	r.adapters[name] = a
	return nil
}

// Get retrieves a registered adapter by name (case-insensitive).
func (r *Registry) Get(name string) (Adapter, bool) {
	a, ok := r.adapters[strings.ToLower(strings.TrimSpace(name))]
	return a, ok
}

// List returns all registered adapters sorted deterministically by name.
func (r *Registry) List() []Adapter {
	names := make([]string, 0, len(r.adapters))
	for name := range r.adapters {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]Adapter, 0, len(names))
	for _, name := range names {
		out = append(out, r.adapters[name])
	}
	return out
}

// Detect picks the best matching adapter using filename extensions and content inspection.
// For JSON files, it inspects top-level keys to separate formal JSON Schemas from JSON samples.
func (r *Registry) Detect(filename string, peek []byte) (Adapter, error) {
	lower := strings.ToLower(filename)

	if strings.HasSuffix(lower, ".schema.json") {
		if a, ok := r.Get("jsonschema"); ok {
			return a, nil
		}
	}

	ext := strings.ToLower(filepath.Ext(lower))
	if ext == ".json" || (ext == "" && looksLikeJSON(peek)) {
		if looksLikeJSONSchema(peek) {
			if a, ok := r.Get("jsonschema"); ok {
				return a, nil
			}
		}
		if a, ok := r.Get("json"); ok {
			return a, nil
		}
	}

	for _, a := range r.List() {
		for _, supportedExt := range a.Extensions() {
			if strings.EqualFold(ext, supportedExt) {
				return a, nil
			}
		}
	}

	// The final extension of a .env.example template is just ".example".
	if filepath.Base(lower) == ".env.example" {
		if a, ok := r.Get("env"); ok {
			return a, nil
		}
	}

	if ext == "" && len(bytes.TrimSpace(peek)) > 0 {
		if a, ok := r.Get("yaml"); ok {
			return a, nil
		}
	}

	return nil, fmt.Errorf("could not detect adapter for %q", filename)
}

func looksLikeJSON(peek []byte) bool {
	trimmed := bytes.TrimSpace(peek)
	return len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[')
}

func looksLikeJSONSchema(peek []byte) bool {
	trimmed := bytes.TrimSpace(peek)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return false
	}
	if _, ok := obj["$schema"]; ok {
		return true
	}
	if _, hasType := obj["type"]; hasType {
		for _, kw := range []string{"properties", "required", "items", "$defs", "definitions", "additionalProperties", "enum", "minimum", "maximum", "minLength", "maxLength"} {
			if _, ok := obj[kw]; ok {
				return true
			}
		}
	}
	return false
}
