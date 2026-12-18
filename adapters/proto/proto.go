// Package protoadapter reads message, enum and service contracts from
// Protocol Buffers (.proto) definition files.
package protoadapter

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// Adapter implements contract.Adapter for .proto files.
type Adapter struct{}

// New creates a Protobuf schema adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "proto" }

// Kind returns KindSchema because a .proto file declares which messages a
// reader accepts.
func (a *Adapter) Kind() contract.Kind { return contract.KindSchema }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".proto"} }

// Parse reads the messages, enums and services of a .proto file. Each becomes
// a property of the root keyed by its fully qualified name.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, errors.New("proto input is not valid UTF-8")
	}
	// Every node needs at least one token, so the token budget also bounds
	// the work done before the node limit applies.
	toks, err := tokenize(string(data), limits.MaxNodes*16+64)
	if err != nil {
		return nil, fmt.Errorf("parse proto: %w", err)
	}
	p := &parser{toks: toks, maxDepth: limits.MaxDepth, depth: 1, file: &protoFile{}}
	if err := p.parseFile(); err != nil {
		return nil, fmt.Errorf("parse proto: %w", err)
	}
	if err := p.file.validate(); err != nil {
		return nil, fmt.Errorf("parse proto: %w", err)
	}

	b := &builder{limits: limits, file: p.file, kinds: map[string]string{}}
	root, err := b.build()
	if err != nil {
		return nil, err
	}
	doc := &contract.Document{
		Format: a.Name(),
		Kind:   a.Kind(),
		Root:   root,
	}
	if p.file.pkg != "" {
		doc.Metadata = map[string]string{"package": p.file.pkg}
	}
	return doc, nil
}

type builder struct {
	limits contract.ParseLimits
	file   *protoFile
	kinds  map[string]string // fully qualified name -> "message" or "enum"
	nodes  int
}

func (b *builder) count() error {
	b.nodes++
	if b.nodes > b.limits.MaxNodes {
		return fmt.Errorf("proto node count exceeds limit of %d", b.limits.MaxNodes)
	}
	return nil
}

// child counts a node at depth 3, below a message or service.
func (b *builder) child() error {
	if b.limits.MaxDepth < 3 {
		return fmt.Errorf("proto nesting depth exceeds limit of %d", b.limits.MaxDepth)
	}
	return b.count()
}

func (b *builder) build() (*contract.Node, error) {
	for _, m := range b.file.messages {
		b.kinds[m.fullName] = "message"
	}
	for _, e := range b.file.enums {
		b.kinds[e.fullName] = "enum"
	}
	root := &contract.Node{
		Path:       "/",
		Types:      []contract.ValueType{contract.TypeObject},
		Properties: map[string]*contract.Node{},
	}
	if err := b.count(); err != nil {
		return nil, err
	}
	for _, m := range b.file.messages {
		node, err := b.message(m)
		if err != nil {
			return nil, err
		}
		root.Properties[m.fullName] = node
	}
	for _, e := range b.file.enums {
		if err := b.count(); err != nil {
			return nil, err
		}
		root.Properties[e.fullName] = enumNode(e)
	}
	for _, s := range b.file.services {
		node, err := b.service(s)
		if err != nil {
			return nil, err
		}
		root.Properties[s.fullName] = node
	}
	return root, nil
}

func (b *builder) message(m *message) (*contract.Node, error) {
	if err := b.count(); err != nil {
		return nil, err
	}
	path := contract.JoinPointer("/", m.fullName)
	node := &contract.Node{
		Path:       path,
		Name:       m.fullName,
		Types:      []contract.ValueType{contract.TypeObject},
		Properties: map[string]*contract.Node{},
		Required:   map[string]bool{},
	}
	node.Constraints.Deprecated = m.deprecated
	for _, f := range m.fields {
		if err := b.count(); err != nil {
			return nil, err
		}
		fieldPath := contract.JoinPointer(path, f.name)
		fieldNode := b.field(fieldPath, f)
		// Messages sit at depth 2, fields at depth 3 and repeated items at depth 4.
		depth := 3
		if fieldNode.Items != nil {
			depth = 4
			if err := b.count(); err != nil {
				return nil, err
			}
		}
		if depth > b.limits.MaxDepth {
			return nil, fmt.Errorf("proto nesting depth exceeds limit of %d", b.limits.MaxDepth)
		}
		node.Properties[f.name] = fieldNode
		if f.label == "required" {
			node.Required[f.name] = true
		}
	}
	// A reserved name accepts whatever the field used to be, so deleting a
	// field and reserving its name is not reported as a removal.
	for _, name := range m.reservedNames {
		if err := b.child(); err != nil {
			return nil, err
		}
		node.Properties[name] = &contract.Node{
			Path:  contract.JoinPointer(path, name),
			Name:  name,
			Types: []contract.ValueType{contract.TypeAny},
		}
	}
	return node, nil
}

var scalarTypes = map[string]struct {
	value contract.ValueType
	wire  string
}{
	"double":   {contract.TypeNumber, "double"},
	"float":    {contract.TypeNumber, "float"},
	"int32":    {contract.TypeInteger, "varint"},
	"int64":    {contract.TypeInteger, "varint"},
	"uint32":   {contract.TypeInteger, "varint"},
	"uint64":   {contract.TypeInteger, "varint"},
	"sint32":   {contract.TypeInteger, "zigzag varint"},
	"sint64":   {contract.TypeInteger, "zigzag varint"},
	"fixed32":  {contract.TypeInteger, "fixed32"},
	"sfixed32": {contract.TypeInteger, "fixed32"},
	"fixed64":  {contract.TypeInteger, "fixed64"},
	"sfixed64": {contract.TypeInteger, "fixed64"},
	"bool":     {contract.TypeBoolean, "varint"},
	"string":   {contract.TypeString, "length-delimited"},
	"bytes":    {contract.TypeString, "length-delimited"},
}

// resolve finds the definition a type reference names, searching from the
// innermost scope outwards like protoc. A type defined in another file keeps
// its written name.
func (b *builder) resolve(scope, name string) (string, string) {
	if _, ok := scalarTypes[name]; ok {
		return name, "scalar"
	}
	if strings.HasPrefix(name, ".") {
		full := name[1:]
		return full, b.kinds[full]
	}
	for {
		candidate := qualify(scope, name)
		if kind, ok := b.kinds[candidate]; ok {
			return candidate, kind
		}
		if scope == "" {
			return name, ""
		}
		if i := strings.LastIndexByte(scope, '.'); i >= 0 {
			scope = scope[:i]
		} else {
			scope = ""
		}
	}
}

// valueType maps a field type to a contract type and its wire encoding. Types
// with the same wire encoding can replace each other without breaking
// existing readers.
func (b *builder) valueType(scope, name string) (contract.ValueType, string) {
	full, kind := b.resolve(scope, name)
	switch kind {
	case "scalar":
		s := scalarTypes[full]
		return s.value, s.wire
	case "enum":
		return contract.TypeString, "enum " + full
	case "message":
		return contract.TypeObject, "message " + full
	}
	if strings.HasPrefix(full, "google.protobuf.") {
		return contract.TypeObject, "message " + full
	}
	return contract.TypeAny, "type " + full
}

func (b *builder) field(path string, f *field) *contract.Node {
	node := &contract.Node{Path: path, Name: f.name}
	var encoding string
	switch {
	case f.keyType != "":
		_, key := b.valueType(f.scope, f.keyType)
		_, value := b.valueType(f.scope, f.valueType)
		node.Types = []contract.ValueType{contract.TypeObject}
		encoding = "map<" + key + ", " + value + ">"
	case f.label == "repeated":
		value, wire := b.valueType(f.scope, f.typ)
		node.Types = []contract.ValueType{contract.TypeArray}
		node.Items = &contract.Node{Path: path + "[]", Name: "[]", Types: []contract.ValueType{value}}
		encoding = wire
	default:
		value, wire := b.valueType(f.scope, f.typ)
		node.Types = []contract.ValueType{value}
		encoding = wire
	}
	if f.group {
		encoding = "group " + f.typ
	}
	format := fmt.Sprintf("field %d, %s", f.number, encoding)
	if f.oneof != "" {
		format += ", oneof " + f.oneof
	}
	node.Constraints.Format = &format
	node.Constraints.Deprecated = f.deprecated
	return node
}

func enumNode(e *enum) *contract.Node {
	node := &contract.Node{
		Path:  contract.JoinPointer("/", e.fullName),
		Name:  e.fullName,
		Types: []contract.ValueType{contract.TypeString},
	}
	for _, v := range e.values {
		node.Constraints.Enum = append(node.Constraints.Enum, fmt.Sprintf("%s = %d", v.name, v.number))
	}
	sort.Strings(node.Constraints.Enum)
	node.Constraints.Deprecated = e.deprecated
	return node
}

func (b *builder) service(s *service) (*contract.Node, error) {
	if err := b.count(); err != nil {
		return nil, err
	}
	path := contract.JoinPointer("/", s.fullName)
	node := &contract.Node{
		Path:       path,
		Name:       s.fullName,
		Types:      []contract.ValueType{contract.TypeObject},
		Properties: map[string]*contract.Node{},
	}
	node.Constraints.Deprecated = s.deprecated
	for _, m := range s.methods {
		if err := b.child(); err != nil {
			return nil, err
		}
		in, _ := b.resolve(s.scope, m.input)
		out, _ := b.resolve(s.scope, m.output)
		if m.inStream {
			in = "stream " + in
		}
		if m.outStream {
			out = "stream " + out
		}
		signature := "rpc (" + in + ") returns (" + out + ")"
		method := &contract.Node{
			Path:  contract.JoinPointer(path, m.name),
			Name:  m.name,
			Types: []contract.ValueType{contract.TypeObject},
		}
		method.Constraints.Format = &signature
		method.Constraints.Deprecated = m.deprecated
		node.Properties[m.name] = method
	}
	return node, nil
}
