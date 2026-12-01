package dsl

import (
	"fmt"
	"strconv"
)

// ParseError is recovered into the diagnostic list by later compiler stages
// instead of aborting the whole compilation at the first mistake.
type ParseError struct {
	Pos     Pos
	Message string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%s: %s", e.Pos, e.Message)
}

type parser struct {
	tokens []Token
	index  int
	errors []ParseError
}

// Parse converts source text into a Rule AST together with every syntax
// error found. A non-nil rule may still be returned when errors are present;
// later stages must not run in that case.
func Parse(src string) (*Rule, []ParseError) {
	p := &parser{tokens: Lex(src)}
	rule := p.parseRule()
	return rule, p.errors
}

func (p *parser) peek() Token { return p.tokens[p.index] }
func (p *parser) next() Token { tok := p.tokens[p.index]; p.index++; return tok }
func (p *parser) atEOF() bool { return p.peek().Kind == EOF }

func (p *parser) errorf(pos Pos, format string, args ...any) {
	p.errors = append(p.errors, ParseError{Pos: pos, Message: fmt.Sprintf(format, args...)})
}

func (p *parser) isKeyword(word string) bool {
	tok := p.peek()
	return tok.Kind == KEYWORD && tok.Lit == word
}

func (p *parser) isWord(word string) bool {
	tok := p.peek()
	return tok.Kind == IDENT && tok.Lit == word
}

func (p *parser) isOp(op string) bool {
	tok := p.peek()
	return tok.Kind == OP && tok.Lit == op
}

func (p *parser) expectKeyword(word string) bool {
	if p.isKeyword(word) {
		p.next()
		return true
	}
	p.errorf(p.peek().Pos, "expected keyword %q, found %q", word, p.peek().Lit)
	return false
}

func (p *parser) expectKind(kind TokenKind, what string) (Token, bool) {
	tok := p.peek()
	if tok.Kind == kind {
		return p.next(), true
	}
	p.errorf(tok.Pos, "expected %s, found %q", what, tok.Lit)
	return tok, false
}

func (p *parser) parseRule() *Rule {
	start := p.peek().Pos
	p.expectKeyword("rule")
	nameTok, _ := p.expectKind(IDENT, "rule name")
	schema := ""
	if p.isWord("uses") {
		// The optional "uses" directive binds the rule to an event schema.
		p.next()
		if tok, good := p.expectKind(STRING, "schema name"); good {
			if text, err := Unquote(tok.Lit); err == nil {
				schema = text
			}
		}
	}
	if _, good := p.expectKind(LBRACE, "\"{\""); !good {
		p.synchronize()
	}
	branches := []WhenBranch{}
	var defaultBody []Stmt
	for !p.atEOF() && !p.checkRBrace() {
		if p.isKeyword("when") {
			branches = append(branches, p.parseWhen())
			continue
		}
		if len(branches) == 0 && defaultBody == nil {
			p.errorf(p.peek().Pos, "rule body must start with a when branch")
		}
		defaultBody = append(defaultBody, p.parseStmt())
	}
	end := p.peek().End
	if _, good := p.expectKind(RBRACE, "\"}\""); !good {
		p.synchronize()
	}
	if !p.atEOF() {
		tok := p.next()
		p.errorf(tok.Pos, "unexpected token %q after rule body", tok.Lit)
	}
	return &Rule{
		node:    node{Pos: start, End: end},
		Name:    nameTok.Lit,
		Schema:  schema,
		When:    branches,
		Default: defaultBody,
	}
}

func (p *parser) checkRBrace() bool {
	tok := p.peek()
	return tok.Kind == RBRACE
}

func (p *parser) parseWhen() WhenBranch {
	start := p.next().Pos // when
	cond := p.parseExpr()
	if _, good := p.expectKind(LBRACE, "\"{\""); !good {
		p.synchronize()
	}
	body := p.parseBlockStmts()
	return WhenBranch{
		node: node{Pos: start, End: p.peek().End},
		Cond: cond,
		Body: body,
	}
}

func (p *parser) parseBlockStmts() []Stmt {
	stmts := []Stmt{}
	for !p.atEOF() && !p.checkRBrace() {
		stmts = append(stmts, p.parseStmt())
	}
	if _, good := p.expectKind(RBRACE, "\"}\""); !good {
		p.synchronize()
	}
	return stmts
}

func (p *parser) parseStmt() Stmt {
	tok := p.peek()
	switch {
	case tok.Kind == KEYWORD && tok.Lit == "let":
		return p.parseLet()
	case tok.Kind == KEYWORD && tok.Lit == "emit":
		return p.parseEmit()
	case tok.Kind == KEYWORD && tok.Lit == "return":
		return p.parseReturn()
	case tok.Kind == KEYWORD && tok.Lit == "if":
		return p.parseIf()
	default:
		p.errorf(tok.Pos, "expected statement (let/emit/return/if), found %q", tok.Lit)
		p.next()
		return &EmitStmt{node: node{Pos: tok.Pos, End: tok.End}}
	}
}

func (p *parser) parseLet() Stmt {
	start := p.next().Pos // let
	name, _ := p.expectKind(IDENT, "variable name")
	if p.isOp("=") {
		p.next()
	} else {
		p.errorf(p.peek().Pos, "expected \"=\" in let binding, found %q", p.peek().Lit)
	}
	init := p.parseExpr()
	return &LetStmt{node: node{Pos: start, End: init.Position()}, Name: name.Lit, Init: init}
}

func (p *parser) parseEmit() Stmt {
	start := p.next().Pos // emit
	message := p.parseExpr()
	return &EmitStmt{node: node{Pos: start, End: message.Position()}, Message: message}
}

func (p *parser) parseReturn() Stmt {
	start := p.next().Pos // return
	if p.checkStmtBoundary() {
		return &ReturnStmt{node: node{Pos: start, End: p.peek().Pos}}
	}
	message := p.parseExpr()
	return &ReturnStmt{node: node{Pos: start, End: message.Position()}, Message: message}
}

func (p *parser) checkStmtBoundary() bool {
	tok := p.peek()
	return tok.Kind == RBRACE || tok.Kind == EOF ||
		(tok.Kind == KEYWORD && (tok.Lit == "let" || tok.Lit == "emit" ||
			tok.Lit == "return" || tok.Lit == "if"))
}

func (p *parser) parseIf() Stmt {
	start := p.next().Pos // if
	cond := p.parseExpr()
	if _, good := p.expectKind(LBRACE, "\"{\""); !good {
		p.synchronize()
	}
	thenBranch := p.parseBlockStmts()
	var elseBranch []Stmt
	if p.isKeyword("else") {
		p.next()
		if p.isKeyword("if") {
			nested := p.parseIf()
			elseBranch = []Stmt{nested}
		} else {
			if _, good := p.expectKind(LBRACE, "\"{\""); !good {
				p.synchronize()
			}
			elseBranch = p.parseBlockStmts()
		}
	}
	return &IfStmt{
		node: node{Pos: start, End: p.peek().End},
		Cond: cond,
		Then: thenBranch,
		Else: elseBranch,
	}
}

// synchronize skips tokens until the next plausible statement boundary so
// that several syntax errors can be reported in one save attempt.
func (p *parser) synchronize() {
	depth := 0
	for !p.atEOF() {
		tok := p.peek()
		switch tok.Kind {
		case LBRACE:
			depth++
		case RBRACE:
			if depth == 0 {
				return
			}
			depth--
		case KEYWORD:
			if depth == 0 && (tok.Lit == "when" || tok.Lit == "let" ||
				tok.Lit == "emit" || tok.Lit == "return" || tok.Lit == "if") {
				return
			}
		}
		p.next()
	}
}

func parseNumber(tok Token) (float64, error) {
	return strconv.ParseFloat(tok.Lit, 64)
}
