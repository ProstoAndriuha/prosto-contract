// Package contract defines the core data model, resource limits, and adapter
// interfaces shared across ProstoContract engines and plugins.
package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
)

// Kind distinguishes structural data samples from formal validation schemas.
type Kind string

const (
	// KindSample represents concrete structural payloads (e.g. JSON, YAML).
	KindSample Kind = "sample"
	// KindSchema represents formal contract schemas (e.g. JSON Schema).
	KindSchema Kind = "schema"
)

// ValueType identifies normalized contract value types across formats.
type ValueType string

const (
	TypeObject  ValueType = "object"
	TypeArray   ValueType = "array"
	TypeString  ValueType = "string"
	TypeInteger ValueType = "integer"
	TypeNumber  ValueType = "number"
	TypeBoolean ValueType = "boolean"
	TypeNull    ValueType = "null"
	TypeAny     ValueType = "any"
	// TypeUnknown records that a sample supplied no values to infer a type.
	TypeUnknown ValueType = "unknown"
)

// Constraints captures validation bounds and metadata on a schema node.
type Constraints struct {
	MinLength        *int
	MaxLength        *int
	Pattern          *string
	Format           *string
	Minimum          *float64
	Maximum          *float64
	ExclusiveMinimum *float64
	ExclusiveMaximum *float64
	MinItems         *int
	MaxItems         *int
	UniqueItems      *bool
	Enum             []string
	Const            *string
	Deprecated       bool
}

// Node represents a single node in a normalized contract tree.
type Node struct {
	Path                 string
	Name                 string
	Types                []ValueType
	Nullable             bool
	Properties           map[string]*Node
	Items                *Node
	Required             map[string]bool
	AdditionalProperties *bool
	Constraints          Constraints
	// ValueHash holds a SHA-256 digest of a normalized scalar sample value so
	// rename detection works without retaining or leaking raw secret values.
	ValueHash string
	// PropertyOrder optionally lists all object property names in source order.
	PropertyOrder []string
}

// Document is the normalized output of an Adapter.
type Document struct {
	Format   string
	Kind     Kind
	Root     *Node
	Metadata map[string]string
}

// ParseLimits protects parsers against untrusted oversized or deeply nested inputs.
type ParseLimits struct {
	MaxBytes int64
	MaxDepth int
	MaxNodes int
}

// DefaultLimits returns conservative safety limits for untrusted inputs.
func DefaultLimits() ParseLimits {
	return ParseLimits{
		MaxBytes: 10 << 20, // 10 MiB
		MaxDepth: 64,
		MaxNodes: 50000,
	}
}

// NormalizeLimits fills zero-valued limit fields with safe defaults.
func NormalizeLimits(l ParseLimits) ParseLimits {
	def := DefaultLimits()
	if l.MaxBytes <= 0 {
		l.MaxBytes = def.MaxBytes
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = def.MaxDepth
	}
	if l.MaxNodes <= 0 {
		l.MaxNodes = def.MaxNodes
	}
	return l
}

// ReadLimited reads at most maxBytes from r and fails with a descriptive error
// if the input exceeds maxBytes.
func ReadLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultLimits().MaxBytes
	}
	lr := io.LimitReader(r, maxBytes+1)
	data, err := io.ReadAll(lr)
	if err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("input exceeds maximum allowed size of %d bytes", maxBytes)
	}
	return data, nil
}

// HashScalar computes a deterministic SHA-256 digest for a typed scalar sample value.
func HashScalar(t ValueType, canonical string) string {
	sum := sha256.Sum256([]byte(string(t) + "\x00" + canonical))
	return hex.EncodeToString(sum[:])
}

// FormatTypes renders a Node's type slice as a deterministic human-readable label.
func FormatTypes(types []ValueType) string {
	if len(types) == 0 {
		return string(TypeAny)
	}
	parts := make([]string, len(types))
	for i, t := range types {
		parts[i] = string(t)
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// JoinPointer appends a property or segment to a JSON Pointer path using RFC 6901 escaping.
func JoinPointer(parent, segment string) string {
	escaped := strings.ReplaceAll(segment, "~", "~0")
	escaped = strings.ReplaceAll(escaped, "/", "~1")
	if parent == "" || parent == "/" {
		return "/" + escaped
	}
	return parent + "/" + escaped
}

// MergeSampleNodes merges two normalized sample nodes into a single union representation.
func MergeSampleNodes(a, b *Node) *Node {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}

	for _, t := range b.Types {
		if !slices.Contains(a.Types, t) {
			a.Types = append(a.Types, t)
		}
	}
	sort.Slice(a.Types, func(i, j int) bool { return a.Types[i] < a.Types[j] })
	a.Nullable = a.Nullable || b.Nullable

	if len(b.Properties) > 0 {
		if a.Properties == nil {
			a.Properties = make(map[string]*Node, len(b.Properties))
		}
		for k, prop := range b.Properties {
			if existing, ok := a.Properties[k]; ok {
				a.Properties[k] = MergeSampleNodes(existing, prop)
			} else {
				a.Properties[k] = prop
			}
		}
	}
	if b.Items != nil {
		a.Items = MergeSampleNodes(a.Items, b.Items)
	}
	if a.ValueHash != b.ValueHash {
		a.ValueHash = ""
	}
	return a
}
