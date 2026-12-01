package dsl

// TokenKind enumerates every lexical unit understood by the rule DSL.
type TokenKind int

const (
	ILLEGAL TokenKind = iota
	EOF
	IDENT   // event, amount, threshold ...
	NUMBER  // 42, 3.14
	STRING  // "block user"
	BOOL    // true, false
	KEYWORD // rule, when, let, if, then, else, emit, return, not, and, or, in
	LPAREN
	RPAREN
	LBRACE
	RBRACE
	OP // + - * / > >= < <= == != =
)

// Token is a single lexical token together with its source position.
type Token struct {
	Kind TokenKind
	Lit  string
	Pos  Pos
	End  Pos
}

var keywords = map[string]bool{
	"rule": true, "when": true, "let": true, "if": true, "then": true,
	"else": true, "emit": true, "return": true, "not": true, "and": true,
	"or": true, "in": true,
}
