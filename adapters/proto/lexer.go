package protoadapter

import (
	"errors"
	"fmt"
	"strings"
)

type tokenKind int

const (
	tokIdent tokenKind = iota
	tokNumber
	tokString
	tokPunct
)

type token struct {
	kind tokenKind
	text string
	line int
}

func (t token) is(text string) bool {
	return (t.kind == tokIdent || t.kind == tokPunct) && t.text == text
}

// tokenize splits a .proto source into identifiers, numbers, strings and
// punctuation. Comments are dropped. A string token holds its unquoted value.
func tokenize(src string, maxTokens int) ([]token, error) {
	var toks []token
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("line %d: unterminated block comment", line)
			}
			line += strings.Count(src[i:i+2+end], "\n")
			i += end + 4
		case c == '"' || c == '\'':
			value, next, err := readString(src, i)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			toks = append(toks, token{kind: tokString, text: value, line: line})
			i = next
		case isLetter(c):
			start := i
			for i < len(src) && (isLetter(src[i]) || isDigit(src[i])) {
				i++
			}
			toks = append(toks, token{kind: tokIdent, text: src[start:i], line: line})
		case isDigit(c) || (c == '.' && i+1 < len(src) && isDigit(src[i+1])):
			start := i
			for i < len(src) && (isLetter(src[i]) || isDigit(src[i]) || src[i] == '.' ||
				((src[i] == '+' || src[i] == '-') && (src[i-1] == 'e' || src[i-1] == 'E') && !strings.HasPrefix(strings.ToLower(src[start:i]), "0x"))) {
				i++
			}
			toks = append(toks, token{kind: tokNumber, text: src[start:i], line: line})
		case strings.IndexByte("{}[]()<>;=,.:-+/", c) >= 0:
			toks = append(toks, token{kind: tokPunct, text: string(c), line: line})
			i++
		default:
			return nil, fmt.Errorf("line %d: unexpected character %q", line, c)
		}
		if len(toks) > maxTokens {
			return nil, fmt.Errorf("proto token count exceeds limit of %d", maxTokens)
		}
	}
	return toks, nil
}

func readString(src string, start int) (string, int, error) {
	quote := src[start]
	var b strings.Builder
	for i := start + 1; i < len(src); i++ {
		switch src[i] {
		case quote:
			return b.String(), i + 1, nil
		case '\n':
			return "", 0, errors.New("unterminated string literal")
		case '\\':
			if i+1 >= len(src) {
				return "", 0, errors.New("unterminated string literal")
			}
			// Escapes only matter for import paths and option values, which are
			// not compared, so the escaped byte is kept as written.
			i++
			b.WriteByte(src[i])
		default:
			b.WriteByte(src[i])
		}
	}
	return "", 0, errors.New("unterminated string literal")
}

func isLetter(c byte) bool { return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
