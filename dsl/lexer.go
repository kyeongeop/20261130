package dsl

import (
	"regexp"
	"strconv"
	"unicode/utf8"
)

// tokenPattern alternatives are ordered deliberately: longer operators and
// keywords must win over shorter prefixes at the same position.
var tokenPattern = regexp.MustCompile(
	`(?P<ws>\s+)` +
		`|(?P<comment>\#[^\n]*|//[^\n]*)` +
		`|(?P<string>"(?:\\.|[^"\\])*")` +
		`|(?P<number>[0-9]+(?:\.[0-9]+)?)` +
		`|(?P<ident>[A-Za-z_][A-Za-z0-9_]*)` +
		`|(?P<op>>=|<=|==|!=|=|>|<|\+|-|\*|/|\.)` +
		`|(?P<lparen>\()` +
		`|(?P<rparen>\))` +
		`|(?P<lbrace>\{)` +
		`|(?P<rbrace>\})`,
)

// Lex tokenizes src. Unterminated strings and unknown characters are kept as
// ILLEGAL tokens so the parser can report them with an exact position.
func Lex(src string) []Token {
	tokens := make([]Token, 0, 32)
	pos := Pos{Line: 1, Col: 1}
	for pos.Offset < len(src) {
		loc := tokenPattern.FindStringSubmatchIndex(src[pos.Offset:])
		if loc == nil || loc[0] != 0 {
			r, size := utf8.DecodeRuneInString(src[pos.Offset:])
			end := advance(pos, src[pos.Offset:pos.Offset+size])
			tokens = append(tokens, Token{Kind: ILLEGAL, Lit: string(r), Pos: pos, End: end})
			pos = end
			continue
		}
		matchStart, matchEnd := loc[0]+pos.Offset, loc[1]+pos.Offset
		text := src[matchStart:matchEnd]
		start := pos
		pos = advance(pos, text)
		group := matchedGroup(tokenPattern, loc)
		if group == "ws" || group == "comment" {
			continue
		}
		tokens = append(tokens, Token{Kind: classify(group, text), Lit: text, Pos: start, End: pos})
	}
	tokens = append(tokens, Token{Kind: EOF, Lit: "", Pos: pos, End: pos})
	return tokens
}

func classify(group, text string) TokenKind {
	switch group {
	case "string":
		return STRING
	case "number":
		return NUMBER
	case "ident":
		if text == "true" || text == "false" {
			return BOOL
		}
		if keywords[text] {
			return KEYWORD
		}
		return IDENT
	case "op":
		return OP
	case "lparen":
		return LPAREN
	case "rparen":
		return RPAREN
	case "lbrace":
		return LBRACE
	case "rbrace":
		return RBRACE
	default:
		return ILLEGAL
	}
}

func matchedGroup(re *regexp.Regexp, loc []int) string {
	names := re.SubexpNames()
	for sub := 1; sub < len(names); sub++ {
		if loc[2*sub] >= 0 && names[sub] != "" {
			return names[sub]
		}
	}
	return ""
}

// advance returns the position immediately after text, counting runes so
// multi-byte characters occupy one column.
func advance(pos Pos, text string) Pos {
	next := pos
	for _, r := range text {
		next.Offset += utf8.RuneLen(r)
		if r == '\n' {
			next.Line++
			next.Col = 1
		} else {
			next.Col++
		}
	}
	return next
}

// Unquote decodes a DSL string literal using Go-style escapes.
func Unquote(lit string) (string, error) {
	return strconv.Unquote(lit)
}
