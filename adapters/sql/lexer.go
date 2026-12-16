package sqladapter

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tokenKind int

const (
	tokenIdent tokenKind = iota
	tokenQuotedIdent
	tokenNumber
	tokenString
	tokenPunct
)

type token struct {
	kind tokenKind
	text string
}

// keyword reports whether t is the unquoted word kw, ignoring case.
func (t token) keyword(kw string) bool {
	return t.kind == tokenIdent && strings.EqualFold(t.text, kw)
}

func (t token) punct(p string) bool {
	return t.kind == tokenPunct && t.text == p
}

// splitStatements tokenizes SQL text and splits it at top-level semicolons.
// Comments are dropped. String literals, quoted identifiers and dollar-quoted
// bodies are kept whole, so semicolons inside them do not end a statement.
func splitStatements(src string) ([][]token, error) {
	var (
		statements [][]token
		current    []token
	)
	flush := func() {
		if len(current) > 0 {
			statements = append(statements, current)
			current = nil
		}
	}

	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case strings.HasPrefix(src[i:], "--"):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				i = len(src)
			} else {
				i += end + 1
			}
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("unterminated block comment at byte %d", i)
			}
			i += end + 4
		case c == ';':
			flush()
			i++
		case c == '\'':
			text, next, err := readQuoted(src, i, '\'', true)
			if err != nil {
				return nil, err
			}
			current = append(current, token{kind: tokenString, text: text})
			i = next
		case c == '"' || c == '`':
			text, next, err := readQuoted(src, i, c, false)
			if err != nil {
				return nil, err
			}
			current = append(current, token{kind: tokenQuotedIdent, text: text})
			i = next
		case c == '[' && startsBracketIdent(src, i):
			end := strings.IndexByte(src[i+1:], ']')
			if end < 0 {
				return nil, fmt.Errorf("unterminated quoted identifier at byte %d", i)
			}
			current = append(current, token{kind: tokenQuotedIdent, text: src[i+1 : i+1+end]})
			i += end + 2
		case c == '$':
			if tag, ok := dollarTag(src[i:]); ok {
				end := strings.Index(src[i+len(tag):], tag)
				if end < 0 {
					return nil, fmt.Errorf("unterminated dollar-quoted string at byte %d", i)
				}
				body := src[i+len(tag) : i+len(tag)+end]
				current = append(current, token{kind: tokenString, text: body})
				i += len(tag)*2 + end
				continue
			}
			current = append(current, token{kind: tokenPunct, text: "$"})
			i++
		case isDigit(c) || (c == '.' && i+1 < len(src) && isDigit(src[i+1])):
			start := i
			for i < len(src) && (isDigit(src[i]) || src[i] == '.') {
				i++
			}
			if i < len(src) && (src[i] == 'e' || src[i] == 'E') {
				j := i + 1
				if j < len(src) && (src[j] == '+' || src[j] == '-') {
					j++
				}
				if j < len(src) && isDigit(src[j]) {
					i = j
					for i < len(src) && isDigit(src[i]) {
						i++
					}
				}
			}
			current = append(current, token{kind: tokenNumber, text: src[start:i]})
		default:
			r, size := utf8.DecodeRuneInString(src[i:])
			if r == '_' || unicode.IsLetter(r) {
				start := i
				i += size
				for i < len(src) {
					r, size = utf8.DecodeRuneInString(src[i:])
					if r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
						break
					}
					i += size
				}
				current = append(current, token{kind: tokenIdent, text: src[start:i]})
				continue
			}
			current = append(current, token{kind: tokenPunct, text: src[i : i+size]})
			i += size
		}
	}
	flush()
	return statements, nil
}

// readQuoted reads a literal that starts at src[start] with the quote q. A
// doubled quote stands for one quote. String literals also accept a backslash
// escape, which MySQL dumps use for quotes inside comments and defaults.
func readQuoted(src string, start int, q byte, backslash bool) (string, int, error) {
	var b strings.Builder
	for i := start + 1; i < len(src); i++ {
		c := src[i]
		switch {
		case backslash && c == '\\' && i+1 < len(src):
			b.WriteByte(src[i+1])
			i++
		case c == q && i+1 < len(src) && src[i+1] == q:
			b.WriteByte(q)
			i++
		case c == q:
			return b.String(), i + 1, nil
		default:
			b.WriteByte(c)
		}
	}
	if q == '\'' {
		return "", 0, fmt.Errorf("unterminated string literal at byte %d", start)
	}
	return "", 0, fmt.Errorf("unterminated quoted identifier at byte %d", start)
}

// startsBracketIdent tells a SQL Server [identifier] apart from an array
// suffix such as int[] or int[3].
func startsBracketIdent(src string, i int) bool {
	if i+1 >= len(src) {
		return false
	}
	next := src[i+1]
	return next != ']' && !isDigit(next) && next != ' ' && next != '\t' && next != '\n' && next != '\r'
}

// dollarTag returns the opening tag of a PostgreSQL dollar-quoted string such
// as $$ or $body$.
func dollarTag(s string) (string, bool) {
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '$' {
			return s[:i+1], true
		}
		if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(i > 1 && isDigit(c)) {
			return "", false
		}
	}
	return "", false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
