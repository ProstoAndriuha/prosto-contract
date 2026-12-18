package protoadapter

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Field numbers above this are invalid in every Protobuf edition.
const maxFieldNumber = 1<<29 - 1

type protoFile struct {
	pkg      string
	messages []*message
	enums    []*enum
	services []*service
}

type message struct {
	fullName      string
	fields        []*field
	reservedNames []string
	reserved      []numberRange
	deprecated    bool
	line          int
}

type field struct {
	name       string
	label      string
	typ        string
	keyType    string
	valueType  string
	group      bool
	number     int64
	oneof      string
	deprecated bool
	scope      string
	line       int
}

type numberRange struct{ from, to int64 }

type enum struct {
	fullName   string
	values     []enumValue
	deprecated bool
}

type enumValue struct {
	name       string
	number     int64
	deprecated bool
}

type service struct {
	fullName   string
	scope      string
	methods    []*method
	deprecated bool
}

type method struct {
	name                string
	input, output       string
	inStream, outStream bool
	deprecated          bool
	line                int
}

type parser struct {
	toks     []token
	pos      int
	maxDepth int
	depth    int
	file     *protoFile
}

func (p *parser) peek(offset int) token {
	if p.pos+offset < len(p.toks) {
		return p.toks[p.pos+offset]
	}
	return token{kind: tokPunct, text: "", line: p.lastLine()}
}

func (p *parser) lastLine() int {
	if len(p.toks) == 0 {
		return 1
	}
	return p.toks[len(p.toks)-1].line
}

func (p *parser) done() bool { return p.pos >= len(p.toks) }

func (p *parser) next() token {
	t := p.peek(0)
	if !p.done() {
		p.pos++
	}
	return t
}

func (p *parser) errorf(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", p.peek(0).line, fmt.Sprintf(format, args...))
}

func (p *parser) expect(text string) error {
	if p.done() || !p.peek(0).is(text) {
		if p.done() {
			return p.errorf("expected %q, found end of input", text)
		}
		return p.errorf("expected %q, found %q", text, p.peek(0).text)
	}
	p.pos++
	return nil
}

func (p *parser) ident() (string, error) {
	t := p.peek(0)
	if p.done() || t.kind != tokIdent {
		return "", p.errorf("expected identifier, found %q", t.text)
	}
	p.pos++
	return t.text, nil
}

// typeName reads a possibly qualified name such as .pkg.Message or pkg.Message.
func (p *parser) typeName() (string, error) {
	var b strings.Builder
	if p.peek(0).is(".") {
		p.pos++
		b.WriteByte('.')
	}
	for {
		name, err := p.ident()
		if err != nil {
			return "", err
		}
		b.WriteString(name)
		if !p.peek(0).is(".") || p.peek(1).kind != tokIdent {
			return b.String(), nil
		}
		p.pos++
		b.WriteByte('.')
	}
}

func (p *parser) enter() error {
	p.depth++
	if p.depth > p.maxDepth {
		return fmt.Errorf("proto nesting depth exceeds limit of %d", p.maxDepth)
	}
	return nil
}

func (p *parser) leave() { p.depth-- }

func (p *parser) parseFile() error {
	for !p.done() {
		t := p.peek(0)
		switch {
		case t.is(";"):
			p.pos++
		case t.is("syntax"), t.is("edition"):
			p.pos++
			if err := p.expect("="); err != nil {
				return err
			}
			if p.peek(0).kind != tokString {
				return p.errorf("expected a quoted %s value", t.text)
			}
			p.pos++
			if err := p.expect(";"); err != nil {
				return err
			}
		case t.is("package"):
			p.pos++
			name, err := p.typeName()
			if err != nil {
				return err
			}
			if strings.HasPrefix(name, ".") {
				return p.errorf("package name must not start with a dot")
			}
			if p.file.pkg != "" {
				return p.errorf("multiple package declarations")
			}
			p.file.pkg = name
			if err := p.expect(";"); err != nil {
				return err
			}
		case t.is("import"):
			p.pos++
			if p.peek(0).is("public") || p.peek(0).is("weak") || p.peek(0).is("option") {
				p.pos++
			}
			if p.peek(0).kind != tokString {
				return p.errorf("expected a quoted import path")
			}
			p.pos++
			if err := p.expect(";"); err != nil {
				return err
			}
		case t.is("option"):
			if _, err := p.optionStatement(); err != nil {
				return err
			}
		case t.is("message"):
			if err := p.parseMessage(p.file.pkg); err != nil {
				return err
			}
		case t.is("enum"):
			if err := p.parseEnum(p.file.pkg); err != nil {
				return err
			}
		case t.is("service"):
			if err := p.parseService(); err != nil {
				return err
			}
		case t.is("extend"):
			if err := p.skipExtend(); err != nil {
				return err
			}
		default:
			return p.errorf("unexpected %q at top level", t.text)
		}
	}
	return nil
}

func qualify(scope, name string) string {
	if scope == "" {
		return name
	}
	return scope + "." + name
}

// optionStatement skips `option name = value;` and reports whether it sets
// deprecated = true.
func (p *parser) optionStatement() (bool, error) {
	p.pos++ // option
	deprecated := p.peek(0).is("deprecated") && p.peek(1).is("=") && p.peek(2).is("true")
	nesting := 0
	for !p.done() {
		t := p.next()
		switch {
		case t.is("{"), t.is("["), t.is("("), t.is("<"):
			nesting++
			if err := p.enter(); err != nil {
				return false, err
			}
		case t.is("}"), t.is("]"), t.is(")"), t.is(">"):
			if nesting == 0 {
				return false, p.errorf("unbalanced %q in option", t.text)
			}
			nesting--
			p.leave()
		case t.is(";") && nesting == 0:
			return deprecated, nil
		}
	}
	return false, p.errorf("unterminated option")
}

// bracketOptions reads `[a = b, ...]` after a field or enum value and reports
// whether one of the options is deprecated = true.
func (p *parser) bracketOptions() (bool, error) {
	if !p.peek(0).is("[") {
		return false, nil
	}
	p.pos++
	deprecated := false
	nesting := 0
	atStart := true
	for !p.done() {
		if nesting == 0 && atStart && p.peek(0).is("deprecated") && p.peek(1).is("=") && p.peek(2).is("true") {
			deprecated = true
		}
		t := p.next()
		atStart = false
		switch {
		case t.is("{"), t.is("["), t.is("("), t.is("<"):
			nesting++
			if err := p.enter(); err != nil {
				return false, err
			}
		case t.is("}"), t.is(")"), t.is(">"):
			if nesting == 0 {
				return false, p.errorf("unbalanced %q in options", t.text)
			}
			nesting--
			p.leave()
		case t.is("]"):
			if nesting == 0 {
				return deprecated, nil
			}
			nesting--
			p.leave()
		case t.is(",") && nesting == 0:
			atStart = true
		}
	}
	return false, p.errorf("unterminated field options")
}

func (p *parser) skipExtend() error {
	p.pos++ // extend
	if _, err := p.typeName(); err != nil {
		return err
	}
	return p.skipBlock()
}

// skipBlock skips a balanced { ... } block.
func (p *parser) skipBlock() error {
	if err := p.expect("{"); err != nil {
		return err
	}
	if err := p.enter(); err != nil {
		return err
	}
	nesting := 1
	for !p.done() {
		t := p.next()
		switch {
		case t.is("{"):
			nesting++
			if err := p.enter(); err != nil {
				return err
			}
		case t.is("}"):
			nesting--
			p.leave()
			if nesting == 0 {
				return nil
			}
		}
	}
	return p.errorf("unterminated block")
}

func (p *parser) number() (int64, error) {
	negative := false
	if p.peek(0).is("-") {
		negative = true
		p.pos++
	}
	t := p.peek(0)
	if t.kind != tokNumber {
		return 0, p.errorf("expected a number, found %q", t.text)
	}
	p.pos++
	text := t.text
	// Protobuf octal literals start with 0, which Go accepts with base 0 only
	// when the 0o prefix is present.
	if len(text) > 1 && text[0] == '0' && text[1] >= '0' && text[1] <= '7' {
		text = "0o" + text[1:]
	}
	n, err := strconv.ParseInt(text, 0, 64)
	if err != nil {
		return 0, fmt.Errorf("line %d: invalid integer %q", t.line, t.text)
	}
	if negative {
		n = -n
	}
	return n, nil
}

func (p *parser) parseMessage(scope string) error {
	line := p.peek(0).line
	p.pos++ // message
	name, err := p.ident()
	if err != nil {
		return err
	}
	msg := &message{fullName: qualify(scope, name), line: line}
	p.file.messages = append(p.file.messages, msg)
	if err := p.expect("{"); err != nil {
		return err
	}
	if err := p.enter(); err != nil {
		return err
	}
	if err := p.messageBody(msg, ""); err != nil {
		return err
	}
	p.leave()
	return nil
}

// messageBody reads declarations up to the closing brace of a message or a
// oneof. oneof is empty for a message body.
func (p *parser) messageBody(msg *message, oneof string) error {
	for {
		if p.done() {
			return p.errorf("unterminated message %s", msg.fullName)
		}
		t := p.peek(0)
		switch {
		case t.is("}"):
			p.pos++
			return nil
		case t.is(";"):
			p.pos++
		case t.is("option"):
			deprecated, err := p.optionStatement()
			if err != nil {
				return err
			}
			if oneof == "" && deprecated {
				msg.deprecated = true
			}
		case oneof == "" && t.is("message") && p.peek(1).kind == tokIdent && p.peek(2).is("{"):
			if err := p.parseMessage(msg.fullName); err != nil {
				return err
			}
		case oneof == "" && t.is("enum") && p.peek(1).kind == tokIdent && p.peek(2).is("{"):
			if err := p.parseEnum(msg.fullName); err != nil {
				return err
			}
		case oneof == "" && t.is("extend") && !p.peek(1).is("="):
			if err := p.skipExtend(); err != nil {
				return err
			}
		case oneof == "" && t.is("oneof") && p.peek(1).kind == tokIdent && p.peek(2).is("{"):
			p.pos++
			name := p.next().text
			p.pos++ // {
			if err := p.enter(); err != nil {
				return err
			}
			if err := p.messageBody(msg, name); err != nil {
				return err
			}
			p.leave()
		case oneof == "" && (t.is("reserved") || t.is("extensions")) && !p.peek(1).is("=") &&
			!(p.peek(1).kind == tokIdent && p.peek(2).is("=")):
			if err := p.reservedStatement(&msg.reserved, &msg.reservedNames); err != nil {
				return err
			}
		default:
			if err := p.parseField(msg, oneof); err != nil {
				return err
			}
		}
	}
}

// reservedStatement reads `reserved 1, 2 to 5, 9 to max;`,
// `reserved "a", "b";` or the edition form `reserved a, b;`. extensions
// ranges are read with the same grammar and also block field numbers.
func (p *parser) reservedStatement(ranges *[]numberRange, names *[]string) error {
	p.pos++ // reserved or extensions
	for {
		t := p.peek(0)
		switch {
		case t.kind == tokString:
			p.pos++
			if names != nil {
				*names = append(*names, t.text)
			}
		case t.kind == tokIdent && !t.is("max"):
			p.pos++
			if names != nil {
				*names = append(*names, t.text)
			}
		default:
			from, err := p.number()
			if err != nil {
				return err
			}
			to := from
			if p.peek(0).is("to") {
				p.pos++
				if p.peek(0).is("max") {
					p.pos++
					to = math.MaxInt64
				} else if to, err = p.number(); err != nil {
					return err
				}
			}
			if to < from {
				return p.errorf("reserved range %d to %d is empty", from, to)
			}
			*ranges = append(*ranges, numberRange{from, to})
		}
		if p.peek(0).is("[") {
			if _, err := p.bracketOptions(); err != nil {
				return err
			}
		}
		if p.peek(0).is(";") {
			p.pos++
			return nil
		}
		if err := p.expect(","); err != nil {
			return err
		}
	}
}

func (p *parser) parseField(msg *message, oneof string) error {
	f := &field{oneof: oneof, scope: msg.fullName, line: p.peek(0).line}
	if t := p.peek(0); t.is("repeated") || t.is("optional") || t.is("required") {
		// A field may itself have a type named like a label, as in `optional optional = 1;`.
		if !p.peek(2).is("=") || p.peek(1).is("group") {
			f.label = t.text
			p.pos++
		}
	}
	if oneof != "" && f.label != "" {
		return p.errorf("oneof field must not have a label")
	}
	switch {
	case p.peek(0).is("map") && p.peek(1).is("<"):
		p.pos += 2
		key, err := p.typeName()
		if err != nil {
			return err
		}
		if err := p.expect(","); err != nil {
			return err
		}
		value, err := p.typeName()
		if err != nil {
			return err
		}
		if err := p.expect(">"); err != nil {
			return err
		}
		if f.label != "" {
			return p.errorf("map field must not have a label")
		}
		f.keyType, f.valueType = key, value
	case p.peek(0).is("group") && p.peek(1).kind == tokIdent:
		p.pos++
		f.group = true
	default:
		typ, err := p.typeName()
		if err != nil {
			return err
		}
		f.typ = typ
	}
	name, err := p.ident()
	if err != nil {
		return err
	}
	f.name = name
	if err := p.expect("="); err != nil {
		return err
	}
	if f.number, err = p.number(); err != nil {
		return err
	}
	if f.number < 1 || f.number > maxFieldNumber {
		return fmt.Errorf("line %d: field %s has number %d outside 1 to %d", f.line, name, f.number, maxFieldNumber)
	}
	if f.deprecated, err = p.bracketOptions(); err != nil {
		return err
	}
	if f.group {
		// proto2 groups declare a nested message and a field named after it in
		// lower case.
		f.typ = qualify(msg.fullName, name)
		f.name = strings.ToLower(name)
		group := &message{fullName: f.typ, line: f.line}
		p.file.messages = append(p.file.messages, group)
		if err := p.expect("{"); err != nil {
			return err
		}
		if err := p.enter(); err != nil {
			return err
		}
		if err := p.messageBody(group, ""); err != nil {
			return err
		}
		p.leave()
	} else if err := p.expect(";"); err != nil {
		return err
	}
	msg.fields = append(msg.fields, f)
	return nil
}

func (p *parser) parseEnum(scope string) error {
	p.pos++ // enum
	name, err := p.ident()
	if err != nil {
		return err
	}
	e := &enum{fullName: qualify(scope, name)}
	p.file.enums = append(p.file.enums, e)
	if err := p.expect("{"); err != nil {
		return err
	}
	if err := p.enter(); err != nil {
		return err
	}
	defer p.leave()
	for {
		if p.done() {
			return p.errorf("unterminated enum %s", e.fullName)
		}
		t := p.peek(0)
		switch {
		case t.is("}"):
			p.pos++
			if len(e.values) == 0 {
				return fmt.Errorf("enum %s has no values", e.fullName)
			}
			return nil
		case t.is(";"):
			p.pos++
		case t.is("option") && !p.peek(1).is("="):
			deprecated, err := p.optionStatement()
			if err != nil {
				return err
			}
			e.deprecated = e.deprecated || deprecated
		case t.is("reserved") && !p.peek(1).is("="):
			var ranges []numberRange
			if err := p.reservedStatement(&ranges, nil); err != nil {
				return err
			}
		default:
			valueName, err := p.ident()
			if err != nil {
				return err
			}
			if err := p.expect("="); err != nil {
				return err
			}
			number, err := p.number()
			if err != nil {
				return err
			}
			if number < math.MinInt32 || number > math.MaxInt32 {
				return p.errorf("enum value %s is outside the int32 range", valueName)
			}
			deprecated, err := p.bracketOptions()
			if err != nil {
				return err
			}
			if err := p.expect(";"); err != nil {
				return err
			}
			e.values = append(e.values, enumValue{name: valueName, number: number, deprecated: deprecated})
		}
	}
}

func (p *parser) parseService() error {
	p.pos++ // service
	name, err := p.ident()
	if err != nil {
		return err
	}
	s := &service{fullName: qualify(p.file.pkg, name), scope: p.file.pkg}
	p.file.services = append(p.file.services, s)
	if err := p.expect("{"); err != nil {
		return err
	}
	if err := p.enter(); err != nil {
		return err
	}
	defer p.leave()
	for {
		if p.done() {
			return p.errorf("unterminated service %s", s.fullName)
		}
		t := p.peek(0)
		switch {
		case t.is("}"):
			p.pos++
			return nil
		case t.is(";"):
			p.pos++
		case t.is("option"):
			deprecated, err := p.optionStatement()
			if err != nil {
				return err
			}
			s.deprecated = s.deprecated || deprecated
		case t.is("rpc"):
			m, err := p.parseMethod()
			if err != nil {
				return err
			}
			s.methods = append(s.methods, m)
		default:
			return p.errorf("unexpected %q in service %s", t.text, s.fullName)
		}
	}
}

func (p *parser) parseMethod() (*method, error) {
	m := &method{line: p.peek(0).line}
	p.pos++ // rpc
	name, err := p.ident()
	if err != nil {
		return nil, err
	}
	m.name = name
	streamType := func() (bool, string, error) {
		if err := p.expect("("); err != nil {
			return false, "", err
		}
		stream := false
		if p.peek(0).is("stream") && !p.peek(1).is(")") && !p.peek(1).is(".") {
			stream = true
			p.pos++
		}
		typ, err := p.typeName()
		if err != nil {
			return false, "", err
		}
		return stream, typ, p.expect(")")
	}
	if m.inStream, m.input, err = streamType(); err != nil {
		return nil, err
	}
	if err := p.expect("returns"); err != nil {
		return nil, err
	}
	if m.outStream, m.output, err = streamType(); err != nil {
		return nil, err
	}
	if p.peek(0).is(";") {
		p.pos++
		return m, nil
	}
	if err := p.expect("{"); err != nil {
		return nil, err
	}
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()
	for {
		if p.done() {
			return nil, p.errorf("unterminated rpc %s", m.name)
		}
		switch t := p.peek(0); {
		case t.is("}"):
			p.pos++
			return m, nil
		case t.is(";"):
			p.pos++
		case t.is("option"):
			deprecated, err := p.optionStatement()
			if err != nil {
				return nil, err
			}
			m.deprecated = m.deprecated || deprecated
		default:
			return nil, p.errorf("unexpected %q in rpc %s", t.text, m.name)
		}
	}
}

// validate rejects the field number and name conflicts that protoc rejects,
// so a reused number inside one file is reported instead of compared.
func (f *protoFile) validate() error {
	for _, msg := range f.messages {
		numbers := map[int64]string{}
		names := map[string]bool{}
		for _, name := range msg.reservedNames {
			names[name] = true
		}
		for _, fl := range msg.fields {
			if other, ok := numbers[fl.number]; ok {
				return fmt.Errorf("line %d: field number %d of %s is used by both %s and %s", fl.line, fl.number, msg.fullName, other, fl.name)
			}
			numbers[fl.number] = fl.name
			for _, r := range msg.reserved {
				if fl.number >= r.from && fl.number <= r.to {
					return fmt.Errorf("line %d: field %s of %s uses reserved number %d", fl.line, fl.name, msg.fullName, fl.number)
				}
			}
			if names[fl.name] {
				return fmt.Errorf("line %d: field name %s of %s is reserved or already used", fl.line, fl.name, msg.fullName)
			}
			names[fl.name] = true
		}
	}
	seen := map[string]bool{}
	for _, msg := range f.messages {
		if seen[msg.fullName] {
			return fmt.Errorf("line %d: %s is defined more than once", msg.line, msg.fullName)
		}
		seen[msg.fullName] = true
	}
	for _, e := range f.enums {
		if seen[e.fullName] {
			return fmt.Errorf("%s is defined more than once", e.fullName)
		}
		seen[e.fullName] = true
	}
	for _, s := range f.services {
		if seen[s.fullName] {
			return fmt.Errorf("%s is defined more than once", s.fullName)
		}
		seen[s.fullName] = true
		methods := map[string]bool{}
		for _, m := range s.methods {
			if methods[m.name] {
				return fmt.Errorf("line %d: rpc %s is defined more than once in %s", m.line, m.name, s.fullName)
			}
			methods[m.name] = true
		}
	}
	if len(seen) == 0 {
		return errors.New("proto input has no message, enum or service definitions")
	}
	return nil
}
