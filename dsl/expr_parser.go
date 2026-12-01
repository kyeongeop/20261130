package dsl

// parseExpr is the expression entry point. Operator precedence climbs from
// the loosest binding (or) down to primary expressions.
func (p *parser) parseExpr() Expr {
	return p.parseOr()
}

func (p *parser) parseOr() Expr {
	left := p.parseAnd()
	for p.isKeyword("or") {
		op := p.next()
		right := p.parseAnd()
		left = &BinaryExpr{
			node:     node{Pos: left.Position(), End: right.Position()},
			Operator: op.Lit,
			Left:     left,
			Right:    right,
		}
	}
	return left
}

func (p *parser) parseAnd() Expr {
	left := p.parseComparison()
	for p.isKeyword("and") {
		op := p.next()
		right := p.parseComparison()
		left = &BinaryExpr{
			node:     node{Pos: left.Position(), End: right.Position()},
			Operator: op.Lit,
			Left:     left,
			Right:    right,
		}
	}
	return left
}

func (p *parser) parseComparison() Expr {
	left := p.parseAdditive()
	for {
		tok := p.peek()
		if tok.Kind == OP && isCompareOp(tok.Lit) {
			p.next()
			right := p.parseAdditive()
			left = &BinaryExpr{
				node:     node{Pos: left.Position(), End: right.Position()},
				Operator: tok.Lit,
				Left:     left,
				Right:    right,
			}
			continue
		}
		if tok.Kind == KEYWORD && tok.Lit == "in" {
			p.next()
			right := p.parseAdditive()
			left = &BinaryExpr{
				node:     node{Pos: left.Position(), End: right.Position()},
				Operator: "in",
				Left:     left,
				Right:    right,
			}
			continue
		}
		return left
	}
}

func isCompareOp(op string) bool {
	switch op {
	case ">", ">=", "<", "<=", "==", "!=":
		return true
	default:
		return false
	}
}

func (p *parser) parseAdditive() Expr {
	left := p.parseMultiplicative()
	for p.isOp("+") || p.isOp("-") {
		op := p.next()
		right := p.parseMultiplicative()
		left = &BinaryExpr{
			node:     node{Pos: left.Position(), End: right.Position()},
			Operator: op.Lit,
			Left:     left,
			Right:    right,
		}
	}
	return left
}

func (p *parser) parseMultiplicative() Expr {
	left := p.parseUnary()
	for p.isOp("*") || p.isOp("/") {
		op := p.next()
		right := p.parseUnary()
		left = &BinaryExpr{
			node:     node{Pos: left.Position(), End: right.Position()},
			Operator: op.Lit,
			Left:     left,
			Right:    right,
		}
	}
	return left
}

func (p *parser) parseUnary() Expr {
	tok := p.peek()
	if tok.Kind == KEYWORD && tok.Lit == "not" {
		p.next()
		value := p.parseUnary()
		return &UnaryExpr{
			node:     node{Pos: tok.Pos, End: value.Position()},
			Operator: "not",
			Value:    value,
		}
	}
	if tok.Kind == OP && tok.Lit == "-" {
		p.next()
		value := p.parseUnary()
		return &UnaryExpr{
			node:     node{Pos: tok.Pos, End: value.Position()},
			Operator: "-",
			Value:    value,
		}
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() Expr {
	tok := p.peek()
	switch tok.Kind {
	case NUMBER:
		p.next()
		num, err := parseNumber(tok)
		if err != nil {
			p.errorf(tok.Pos, "invalid number literal %q", tok.Lit)
		}
		return &LiteralExpr{
			node: node{Pos: tok.Pos, End: tok.End},
			Kind: NUMBER,
			Raw:  tok.Lit,
			Num:  num,
		}
	case STRING:
		p.next()
		text, err := Unquote(tok.Lit)
		if err != nil {
			p.errorf(tok.Pos, "invalid string literal: %v", err)
		}
		return &LiteralExpr{
			node: node{Pos: tok.Pos, End: tok.End},
			Kind: STRING,
			Raw:  tok.Lit,
			Text: text,
		}
	case BOOL:
		p.next()
		return &LiteralExpr{
			node: node{Pos: tok.Pos, End: tok.End},
			Kind: BOOL,
			Raw:  tok.Lit,
			Bool: tok.Lit == "true",
		}
	case LPAREN:
		p.next()
		inner := p.parseExpr()
		p.expectKind(RPAREN, "\")\"")
		return inner
	case IDENT:
		return p.parseIdentOrField()
	default:
		p.errorf(tok.Pos, "expected expression, found %q", tok.Lit)
		p.next()
		return &LiteralExpr{node: node{Pos: tok.Pos, End: tok.End}, Kind: ILLEGAL}
	}
}

func (p *parser) parseIdentOrField() Expr {
	tok := p.next()
	if isFieldReceiver(tok.Lit) && p.isOp(".") {
		p.next()
		if p.peek().Kind != IDENT {
			p.errorf(p.peek().Pos, "expected field name after \".\", found %q", p.peek().Lit)
			return &IdentExpr{node: node{Pos: tok.Pos, End: tok.End}, Name: tok.Lit}
		}
		member := p.next()
		return &FieldExpr{
			node:  node{Pos: tok.Pos, End: member.End},
			Event: tok.Lit,
			Name:  member.Lit,
		}
	}
	return &IdentExpr{
		node: node{Pos: tok.Pos, End: tok.End},
		Name: tok.Lit,
	}
}

func isFieldReceiver(name string) bool {
	return name == "event"
}
