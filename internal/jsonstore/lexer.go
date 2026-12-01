package jsonstore

import (
	"strings"
	"unicode"
)

type tokenKind int

const (
	tkEOF tokenKind = iota
	tkWord
	tkNumber
	tkString
	tkPunct
	tkParam
)

type token struct {
	kind tokenKind
	val  string
}

// lex performs a small hand-written SQL tokenisation pass.
func lex(sql string) ([]token, error) {
	var out []token
	runes := []rune(sql)
	for i := 0; i < len(runes); {
		ch := runes[i]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			i++
		case ch == '?':
			out = append(out, token{tkParam, "?"})
			i++
		case ch == '\'':
			j := i + 1
			var b strings.Builder
			for j < len(runes) {
				if runes[j] == '\'' {
					if j+1 < len(runes) && runes[j+1] == '\'' {
						b.WriteRune('\'')
						j += 2
						continue
					}
					out = append(out, token{tkString, b.String()})
					i = j + 1
					goto next
				}
				b.WriteRune(runes[j])
				j++
			}
			return nil, errSyntax
		case isIdentStart(ch):
			j := i + 1
			for j < len(runes) && isIdentPart(runes[j]) {
				j++
			}
			out = append(out, token{tkWord, string(runes[i:j])})
			i = j
		case unicode.IsDigit(ch):
			j := i + 1
			for j < len(runes) && (unicode.IsDigit(runes[j]) || runes[j] == '.') {
				j++
			}
			out = append(out, token{tkNumber, string(runes[i:j])})
			i = j
		case strings.ContainsRune("(),*=;", ch):
			out = append(out, token{tkPunct, string(ch)})
			i++
		default:
			return nil, errSyntax
		}
	next:
	}
	out = append(out, token{tkEOF, ""})
	return out, nil
}

func isIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isIdentPart(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// isKeyword reports whether word matches keyword case-insensitively.
func isKeyword(word, keyword string) bool {
	return strings.EqualFold(word, keyword)
}
