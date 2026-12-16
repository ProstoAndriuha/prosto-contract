package graphqladapter

import (
	"fmt"
	"strings"
)

type tokenKind int

const (
	tokenName tokenKind = iota
	tokenPunct
	tokenNumber
	tokenString
)

type token struct {
	kind tokenKind
	text string
	line int
}

func (t token) is(kind tokenKind, text string) bool {
	return t.kind == kind && t.text == text
}

// lex splits GraphQL SDL into tokens. Whitespace, commas and # comments are
// insignificant. String and block string values are not decoded because the
// adapter only needs to know where they end.
func lex(src string) ([]token, error) {
	src = strings.TrimPrefix(src, "\uFEFF")
	var toks []token
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r' || c == ',':
			i++
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], `"""`):
			start := line
			j := i + 3
			for {
				if j >= len(src) {
					return nil, fmt.Errorf("unterminated block string starting on line %d", start)
				}
				if strings.HasPrefix(src[j:], `\"""`) {
					j += 4
					continue
				}
				if strings.HasPrefix(src[j:], `"""`) {
					break
				}
				if src[j] == '\n' {
					line++
				}
				j++
			}
			toks = append(toks, token{kind: tokenString, line: start})
			i = j + 3
		case c == '"':
			j := i + 1
			for {
				if j >= len(src) || src[j] == '\n' {
					return nil, fmt.Errorf("unterminated string on line %d", line)
				}
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == '"' {
					break
				}
				j++
			}
			toks = append(toks, token{kind: tokenString, line: line})
			i = j + 1
		case strings.HasPrefix(src[i:], "..."):
			toks = append(toks, token{kind: tokenPunct, text: "...", line: line})
			i += 3
		case strings.IndexByte("!$&()=:@[]{}|", c) >= 0:
			toks = append(toks, token{kind: tokenPunct, text: string(c), line: line})
			i++
		case isNameStart(c):
			j := i + 1
			for j < len(src) && (isNameStart(src[j]) || isDigit(src[j])) {
				j++
			}
			toks = append(toks, token{kind: tokenName, text: src[i:j], line: line})
			i = j
		case c == '-' || isDigit(c):
			j := i + 1
			for j < len(src) && (isDigit(src[j]) || strings.IndexByte(".eE+-", src[j]) >= 0) {
				j++
			}
			toks = append(toks, token{kind: tokenNumber, text: src[i:j], line: line})
			i = j
		default:
			return nil, fmt.Errorf("unexpected character %q on line %d", rune(c), line)
		}
	}
	return toks, nil
}

func isNameStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
