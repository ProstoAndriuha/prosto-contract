// Package graphqladapter reads type contracts from GraphQL SDL schema files.
package graphqladapter

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"unicode/utf8"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// Adapter implements contract.Adapter for GraphQL SDL files.
type Adapter struct{}

// New creates a GraphQL SDL schema adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "graphql" }

// Kind returns KindSchema because SDL declares which operations a server accepts.
func (a *Adapter) Kind() contract.Kind { return contract.KindSchema }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".graphql", ".graphqls", ".gql"} }

// Parse reads the type definitions and extensions of a GraphQL schema. Each
// named type becomes a property of the root; fields, input fields and
// arguments become properties of their type.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, errors.New("graphql input is not valid UTF-8")
	}
	toks, err := lex(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse graphql: %w", err)
	}
	p := &parser{toks: toks, types: map[string]*typeDef{}, maxLists: limits.MaxDepth}
	if err := p.document(); err != nil {
		return nil, fmt.Errorf("parse graphql: %w", err)
	}
	if len(p.types) == 0 {
		return nil, errors.New("graphql input has no type definitions")
	}
	b := &builder{limits: limits, types: p.types}
	root, err := b.build()
	if err != nil {
		return nil, err
	}
	return &contract.Document{
		Format: a.Name(),
		Kind:   a.Kind(),
		Root:   root,
	}, nil
}

// Type definition kinds, as written after `type`, `interface`, ... in SDL.
const (
	kindObject    = "type"
	kindInterface = "interface"
	kindInput     = "input"
	kindEnum      = "enum"
	kindUnion     = "union"
	kindScalar    = "scalar"
)

type typeRef struct {
	named   string
	list    *typeRef
	nonNull bool
}

func (t *typeRef) lists() int {
	if t.list == nil {
		return 0
	}
	return 1 + t.list.lists()
}

type inputValue struct {
	name       string
	ref        *typeRef
	hasDefault bool
	deprecated bool
}

type field struct {
	name       string
	ref        *typeRef
	args       []inputValue
	deprecated bool
}

type typeDef struct {
	name    string
	kind    string
	fields  []field
	inputs  []inputValue
	values  []string
	members []string
	seen    map[string]bool
}

func (t *typeDef) claim(name string) error {
	if t.seen[name] {
		return fmt.Errorf("type %q defines %q more than once", t.name, name)
	}
	t.seen[name] = true
	return nil
}

type parser struct {
	toks     []token
	pos      int
	types    map[string]*typeDef
	maxLists int
}

func (p *parser) eof() bool { return p.pos >= len(p.toks) }

func (p *parser) peek() token {
	if p.eof() {
		return token{kind: -1}
	}
	return p.toks[p.pos]
}

func (p *parser) unexpected(want string) error {
	if p.eof() {
		return fmt.Errorf("expected %s, got end of input", want)
	}
	t := p.toks[p.pos]
	text := t.text
	if t.kind == tokenString {
		text = "string"
	}
	return fmt.Errorf("expected %s, got %q on line %d", want, text, t.line)
}

func (p *parser) punct(s string) bool {
	if p.peek().is(tokenPunct, s) {
		p.pos++
		return true
	}
	return false
}

func (p *parser) expectPunct(s string) error {
	if !p.punct(s) {
		return p.unexpected(fmt.Sprintf("%q", s))
	}
	return nil
}

func (p *parser) keyword(s string) bool {
	if p.peek().is(tokenName, s) {
		p.pos++
		return true
	}
	return false
}

func (p *parser) name() (string, error) {
	t := p.peek()
	if t.kind != tokenName {
		return "", p.unexpected("a name")
	}
	p.pos++
	return t.text, nil
}

func (p *parser) description() {
	if p.peek().kind == tokenString {
		p.pos++
	}
}

func (p *parser) document() error {
	for !p.eof() {
		p.description()
		t := p.peek()
		if t.is(tokenPunct, "{") {
			return fmt.Errorf("line %d holds an operation, not a schema definition", t.line)
		}
		word, err := p.name()
		if err != nil {
			return err
		}
		extend := false
		if word == "extend" {
			extend = true
			if word, err = p.name(); err != nil {
				return err
			}
		}
		switch word {
		case kindObject, kindInterface, kindInput, kindEnum, kindUnion, kindScalar:
			err = p.typeDefinition(word, extend)
		case "schema":
			err = p.schemaDefinition()
		case "directive":
			if extend {
				return fmt.Errorf("unexpected %q after \"extend\" on line %d", word, t.line)
			}
			err = p.directiveDefinition()
		case "query", "mutation", "subscription", "fragment":
			return fmt.Errorf("line %d holds an operation, not a schema definition", t.line)
		default:
			return fmt.Errorf("unexpected %q on line %d", word, t.line)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *parser) typeDefinition(kind string, extend bool) error {
	line := p.peek().line
	name, err := p.name()
	if err != nil {
		return err
	}
	t, exists := p.types[name]
	switch {
	case exists && !extend:
		return fmt.Errorf("type %q is defined more than once (line %d)", name, line)
	case exists && t.kind != kind:
		return fmt.Errorf("line %d extends %s %q as %s", line, t.kind, name, kind)
	case !exists:
		t = &typeDef{name: name, kind: kind, seen: map[string]bool{}}
		p.types[name] = t
	}

	switch kind {
	case kindObject, kindInterface:
		if p.keyword("implements") {
			p.punct("&")
			if _, err := p.name(); err != nil {
				return err
			}
			for p.punct("&") {
				if _, err := p.name(); err != nil {
					return err
				}
			}
		}
		if _, err := p.directives(); err != nil {
			return err
		}
		if p.punct("{") {
			return p.fields(t)
		}
	case kindInput:
		if _, err := p.directives(); err != nil {
			return err
		}
		if p.punct("{") {
			for !p.punct("}") {
				v, err := p.inputValue()
				if err != nil {
					return err
				}
				if err := t.claim(v.name); err != nil {
					return err
				}
				t.inputs = append(t.inputs, v)
			}
		}
	case kindEnum:
		if _, err := p.directives(); err != nil {
			return err
		}
		if p.punct("{") {
			for !p.punct("}") {
				p.description()
				v, err := p.name()
				if err != nil {
					return err
				}
				if err := t.claim(v); err != nil {
					return err
				}
				t.values = append(t.values, v)
				if _, err := p.directives(); err != nil {
					return err
				}
			}
		}
	case kindUnion:
		if _, err := p.directives(); err != nil {
			return err
		}
		if p.punct("=") {
			p.punct("|")
			for {
				m, err := p.name()
				if err != nil {
					return err
				}
				if err := t.claim(m); err != nil {
					return err
				}
				t.members = append(t.members, m)
				if !p.punct("|") {
					break
				}
			}
		}
	case kindScalar:
		if _, err := p.directives(); err != nil {
			return err
		}
	}
	return nil
}

func (p *parser) fields(t *typeDef) error {
	for !p.punct("}") {
		p.description()
		name, err := p.name()
		if err != nil {
			return err
		}
		if err := t.claim(name); err != nil {
			return err
		}
		f := field{name: name}
		if p.punct("(") {
			args := map[string]bool{}
			for !p.punct(")") {
				v, err := p.inputValue()
				if err != nil {
					return err
				}
				if args[v.name] {
					return fmt.Errorf("field %s.%s defines argument %q more than once", t.name, name, v.name)
				}
				args[v.name] = true
				f.args = append(f.args, v)
			}
		}
		if err := p.expectPunct(":"); err != nil {
			return err
		}
		if f.ref, err = p.typeRef(0); err != nil {
			return err
		}
		if f.deprecated, err = p.directives(); err != nil {
			return err
		}
		t.fields = append(t.fields, f)
	}
	return nil
}

// inputValue reads an argument or input field: name: Type [= default] @directives.
func (p *parser) inputValue() (inputValue, error) {
	p.description()
	name, err := p.name()
	if err != nil {
		return inputValue{}, err
	}
	v := inputValue{name: name}
	if err := p.expectPunct(":"); err != nil {
		return v, err
	}
	if v.ref, err = p.typeRef(0); err != nil {
		return v, err
	}
	if p.punct("=") {
		v.hasDefault = true
		if err := p.skipValue(); err != nil {
			return v, err
		}
	}
	v.deprecated, err = p.directives()
	return v, err
}

func (p *parser) typeRef(depth int) (*typeRef, error) {
	if depth > p.maxLists {
		return nil, fmt.Errorf("list type nesting exceeds limit of %d", p.maxLists)
	}
	ref := &typeRef{}
	if p.punct("[") {
		inner, err := p.typeRef(depth + 1)
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct("]"); err != nil {
			return nil, err
		}
		ref.list = inner
	} else {
		name, err := p.name()
		if err != nil {
			return nil, p.unexpected("a type")
		}
		ref.named = name
	}
	ref.nonNull = p.punct("!")
	return ref, nil
}

// directives skips @name(args) directives and reports whether @deprecated was one of them.
func (p *parser) directives() (bool, error) {
	deprecated := false
	for p.punct("@") {
		name, err := p.name()
		if err != nil {
			return false, err
		}
		if name == "deprecated" {
			deprecated = true
		}
		if p.peek().is(tokenPunct, "(") {
			if err := p.skipBalanced(); err != nil {
				return false, err
			}
		}
	}
	return deprecated, nil
}

func (p *parser) skipValue() error {
	t := p.peek()
	switch {
	case t.is(tokenPunct, "[") || t.is(tokenPunct, "{"):
		return p.skipBalanced()
	case t.is(tokenPunct, "$"):
		p.pos++
		_, err := p.name()
		return err
	case t.kind == tokenName || t.kind == tokenNumber || t.kind == tokenString:
		p.pos++
		return nil
	}
	return p.unexpected("a value")
}

// skipBalanced skips from an opening (, [ or { to its matching closer.
func (p *parser) skipBalanced() error {
	pairs := map[string]string{"(": ")", "[": "]", "{": "}"}
	var stack []string
	start := p.peek().line
	for !p.eof() {
		t := p.toks[p.pos]
		p.pos++
		if t.kind != tokenPunct {
			continue
		}
		if closer, ok := pairs[t.text]; ok {
			stack = append(stack, closer)
			continue
		}
		if len(stack) > 0 && t.text == stack[len(stack)-1] {
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return nil
			}
		} else if t.text == ")" || t.text == "]" || t.text == "}" {
			return fmt.Errorf("unbalanced %q on line %d", t.text, t.line)
		}
	}
	return fmt.Errorf("unclosed bracket starting on line %d", start)
}

// schemaDefinition skips `schema @directives { query: Query ... }`.
func (p *parser) schemaDefinition() error {
	if _, err := p.directives(); err != nil {
		return err
	}
	if p.peek().is(tokenPunct, "{") {
		return p.skipBalanced()
	}
	return nil
}

// directiveDefinition skips `directive @name(args) repeatable on LOCATION | ...`.
func (p *parser) directiveDefinition() error {
	if err := p.expectPunct("@"); err != nil {
		return err
	}
	if _, err := p.name(); err != nil {
		return err
	}
	if p.peek().is(tokenPunct, "(") {
		if err := p.skipBalanced(); err != nil {
			return err
		}
	}
	p.keyword("repeatable")
	if !p.keyword("on") {
		return p.unexpected(`"on"`)
	}
	p.punct("|")
	for {
		if _, err := p.name(); err != nil {
			return err
		}
		if !p.punct("|") {
			return nil
		}
	}
}

type builder struct {
	limits contract.ParseLimits
	types  map[string]*typeDef
	nodes  int
}

func (b *builder) count(n int) error {
	b.nodes += n
	if b.nodes > b.limits.MaxNodes {
		return fmt.Errorf("graphql node count exceeds limit of %d", b.limits.MaxNodes)
	}
	return nil
}

func (b *builder) build() (*contract.Node, error) {
	if b.limits.MaxDepth < 2 {
		return nil, fmt.Errorf("graphql nesting depth exceeds limit of %d", b.limits.MaxDepth)
	}
	root := &contract.Node{
		Path:       "/",
		Types:      []contract.ValueType{contract.TypeObject},
		Properties: map[string]*contract.Node{},
	}
	if err := b.count(1); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(b.types))
	for name := range b.types {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		node, err := b.typeNode(b.types[name])
		if err != nil {
			return nil, err
		}
		root.Properties[name] = node
	}
	return root, nil
}

func (b *builder) typeNode(t *typeDef) (*contract.Node, error) {
	if err := b.count(1); err != nil {
		return nil, err
	}
	kind := t.kind
	node := &contract.Node{
		Path:        contract.JoinPointer("/", t.name),
		Name:        t.name,
		Constraints: contract.Constraints{Format: &kind},
	}
	switch t.kind {
	case kindEnum:
		node.Types = []contract.ValueType{contract.TypeString}
		node.Constraints.Enum = append([]string{}, t.values...)
		return node, nil
	case kindUnion:
		node.Types = []contract.ValueType{contract.TypeObject}
		node.Constraints.Enum = append([]string{}, t.members...)
		return node, nil
	case kindScalar:
		node.Types = []contract.ValueType{contract.TypeAny}
		return node, nil
	}

	node.Types = []contract.ValueType{contract.TypeObject}
	node.Properties = map[string]*contract.Node{}
	node.Required = map[string]bool{}
	add := func(key string, ref *typeRef, input, required, deprecated bool) error {
		if b.limits.MaxDepth < 3+ref.lists() {
			return fmt.Errorf("graphql nesting depth exceeds limit of %d", b.limits.MaxDepth)
		}
		if err := b.count(1 + ref.lists()); err != nil {
			return err
		}
		n := b.valueNode(contract.JoinPointer(node.Path, key), key, ref, input)
		n.Constraints.Deprecated = deprecated
		node.Properties[key] = n
		if required {
			node.Required[key] = true
		}
		return nil
	}
	for _, f := range t.fields {
		if err := add(f.name, f.ref, false, false, f.deprecated); err != nil {
			return nil, err
		}
		for _, arg := range f.args {
			key := f.name + "(" + arg.name + ")"
			if err := add(key, arg.ref, true, arg.ref.nonNull && !arg.hasDefault, arg.deprecated); err != nil {
				return nil, err
			}
		}
	}
	for _, v := range t.inputs {
		if err := add(v.name, v.ref, true, v.ref.nonNull && !v.hasDefault, v.deprecated); err != nil {
			return nil, err
		}
	}
	return node, nil
}

// valueNode maps a GraphQL type reference to a contract node. Input positions
// (arguments and input fields) record nullability; output fields do not, because
// the diff engine treats added nullability as safe, which only holds for inputs.
func (b *builder) valueNode(path, name string, ref *typeRef, input bool) *contract.Node {
	node := &contract.Node{Path: path, Name: name, Nullable: input && !ref.nonNull}
	if ref.list != nil {
		node.Types = []contract.ValueType{contract.TypeArray}
		node.Items = b.valueNode(path+"[]", "[]", ref.list, input)
		return node
	}
	switch ref.named {
	case "Int":
		node.Types = []contract.ValueType{contract.TypeInteger}
	case "Float":
		node.Types = []contract.ValueType{contract.TypeNumber}
	case "String":
		node.Types = []contract.ValueType{contract.TypeString}
	case "Boolean":
		node.Types = []contract.ValueType{contract.TypeBoolean}
	case "ID":
		format := "ID"
		node.Types = []contract.ValueType{contract.TypeString}
		node.Constraints.Format = &format
	default:
		format := ref.named
		node.Constraints.Format = &format
		t, ok := b.types[ref.named]
		switch {
		case !ok || t.kind == kindScalar:
			node.Types = []contract.ValueType{contract.TypeAny}
		case t.kind == kindEnum:
			node.Types = []contract.ValueType{contract.TypeString}
		default:
			node.Types = []contract.ValueType{contract.TypeObject}
		}
	}
	return node
}
