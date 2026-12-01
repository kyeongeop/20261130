package jsonstore

import (
	"strconv"
	"strings"
)

type planKind int

const (
	pkCreate planKind = iota
	pkInsert
	pkUpdate
	pkDelete
	pkSelect
)

type predicate struct {
	column     string
	paramIndex int
}

type orderSpec struct {
	column string
	desc   bool
}

type plan struct {
	kind         planKind
	table        string
	ifNotExists  bool
	columns      []string
	star         bool
	setColumns   []string
	where        []predicate
	order        *orderSpec
	limit        int
	placeholders int
}

type parser struct {
	tokens []token
	pos    int
	plan   plan
}

func (p *parser) peek() token { return p.tokens[p.pos] }
func (p *parser) next() token { t := p.tokens[p.pos]; p.pos++; return t }

func (p *parser) expectWord(keyword string) error {
	t := p.next()
	if t.kind != tkWord || !isKeyword(t.val, keyword) {
		return errSyntax
	}
	return nil
}

func (p *parser) expectPunct(sym string) error {
	t := p.next()
	if t.kind != tkPunct || t.val != sym {
		return errSyntax
	}
	return nil
}

func (p *parser) ident() (string, error) {
	t := p.next()
	if t.kind != tkWord {
		return "", errSyntax
	}
	return t.val, nil
}

// parse tokenises sql and converts it into an executable plan.
func parse(sql string) (*plan, error) {
	tokens, err := lex(strings.TrimSuffix(sql, ";"))
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens, plan: plan{limit: -1}}
	head := p.next()
	if head.kind != tkWord {
		return nil, errSyntax
	}
	switch {
	case isKeyword(head.val, "CREATE"):
		err = p.parseCreate()
	case isKeyword(head.val, "INSERT"):
		err = p.parseInsert()
	case isKeyword(head.val, "UPDATE"):
		err = p.parseUpdate()
	case isKeyword(head.val, "DELETE"):
		err = p.parseDelete()
	case isKeyword(head.val, "SELECT"):
		err = p.parseSelect()
	default:
		err = errSyntax
	}
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tkEOF {
		return nil, errSyntax
	}
	return &p.plan, nil
}

func (p *parser) parseCreate() error {
	if err := p.expectWord("TABLE"); err != nil {
		return err
	}
	if p.peek().kind == tkWord && isKeyword(p.peek().val, "IF") {
		p.next()
		if err := p.expectWord("NOT"); err != nil {
			return err
		}
		if err := p.expectWord("EXISTS"); err != nil {
			return err
		}
		p.plan.ifNotExists = true
	}
	name, err := p.ident()
	if err != nil {
		return err
	}
	p.plan.table = name
	if err := p.expectPunct("("); err != nil {
		return err
	}
	for {
		col, err := p.ident()
		if err != nil {
			return err
		}
		p.plan.columns = append(p.plan.columns, col)
		// Consume the column type and inline constraints such as
		// "VARCHAR(64) PRIMARY KEY" or "INTEGER NOT NULL" until the next
		// column separator.
		for p.peek().kind != tkPunct && p.peek().kind != tkEOF {
			p.next()
			if p.peek().kind == tkPunct && p.peek().val == "(" {
				depth := 0
				for {
					t := p.next()
					if t.kind == tkEOF {
						return errSyntax
					}
					if t.kind == tkPunct && t.val == "(" {
						depth++
					}
					if t.kind == tkPunct && t.val == ")" {
						depth--
						if depth == 0 {
							break
						}
					}
				}
			}
		}
		if p.peek().kind == tkPunct && p.peek().val == "," {
			p.next()
			continue
		}
		break
	}
	return p.expectPunct(")")
}

func (p *parser) parseInsert() error {
	p.plan.kind = pkInsert
	if err := p.expectWord("INTO"); err != nil {
		return err
	}
	name, err := p.ident()
	if err != nil {
		return err
	}
	p.plan.table = name
	if err := p.expectPunct("("); err != nil {
		return err
	}
	for {
		col, err := p.ident()
		if err != nil {
			return err
		}
		p.plan.columns = append(p.plan.columns, col)
		if p.peek().kind == tkPunct && p.peek().val == "," {
			p.next()
			continue
		}
		break
	}
	if err := p.expectPunct(")"); err != nil {
		return err
	}
	if err := p.expectWord("VALUES"); err != nil {
		return err
	}
	if err := p.expectPunct("("); err != nil {
		return err
	}
	for {
		t := p.next()
		if t.kind != tkParam {
			return errSyntax
		}
		p.plan.placeholders++
		if p.peek().kind == tkPunct && p.peek().val == "," {
			p.next()
			continue
		}
		break
	}
	if err := p.expectPunct(")"); err != nil {
		return err
	}
	if len(p.plan.columns) != p.plan.placeholders {
		return errArgCount
	}
	return nil
}

func (p *parser) parseUpdate() error {
	p.plan.kind = pkUpdate
	name, err := p.ident()
	if err != nil {
		return err
	}
	p.plan.table = name
	if err := p.expectWord("SET"); err != nil {
		return err
	}
	for {
		col, err := p.ident()
		if err != nil {
			return err
		}
		if err := p.expectPunct("="); err != nil {
			return err
		}
		if t := p.next(); t.kind != tkParam {
			return errSyntax
		}
		p.plan.setColumns = append(p.plan.setColumns, col)
		p.plan.placeholders++
		if p.peek().kind == tkPunct && p.peek().val == "," {
			p.next()
			continue
		}
		break
	}
	return p.parseWhere()
}

func (p *parser) parseDelete() error {
	p.plan.kind = pkDelete
	if err := p.expectWord("FROM"); err != nil {
		return err
	}
	name, err := p.ident()
	if err != nil {
		return err
	}
	p.plan.table = name
	return p.parseWhere()
}

func (p *parser) parseSelect() error {
	p.plan.kind = pkSelect
	if p.peek().kind == tkPunct && p.peek().val == "*" {
		p.next()
		p.plan.star = true
	} else {
		for {
			col, err := p.ident()
			if err != nil {
				return err
			}
			p.plan.columns = append(p.plan.columns, col)
			if p.peek().kind == tkPunct && p.peek().val == "," {
				p.next()
				continue
			}
			break
		}
	}
	if err := p.expectWord("FROM"); err != nil {
		return err
	}
	name, err := p.ident()
	if err != nil {
		return err
	}
	p.plan.table = name
	if err := p.parseWhere(); err != nil {
		return err
	}
	if p.peek().kind == tkWord && isKeyword(p.peek().val, "ORDER") {
		p.next()
		if err := p.expectWord("BY"); err != nil {
			return err
		}
		col, err := p.ident()
		if err != nil {
			return err
		}
		spec := &orderSpec{column: col}
		if p.peek().kind == tkWord {
			switch {
			case isKeyword(p.peek().val, "ASC"):
				p.next()
			case isKeyword(p.peek().val, "DESC"):
				p.next()
				spec.desc = true
			}
		}
		p.plan.order = spec
	}
	if p.peek().kind == tkWord && isKeyword(p.peek().val, "LIMIT") {
		p.next()
		t := p.next()
		if t.kind != tkNumber {
			return errSyntax
		}
		n, err := strconv.Atoi(t.val)
		if err != nil || n < 0 {
			return errSyntax
		}
		p.plan.limit = n
	}
	return nil
}

// parseWhere consumes "WHERE col = ? [AND ...]" and records placeholder order.
func (p *parser) parseWhere() error {
	if p.peek().kind != tkWord || !isKeyword(p.peek().val, "WHERE") {
		return nil
	}
	p.next()
	for {
		col, err := p.ident()
		if err != nil {
			return err
		}
		if err := p.expectPunct("="); err != nil {
			return err
		}
		if t := p.next(); t.kind != tkParam {
			return errSyntax
		}
		p.plan.where = append(p.plan.where, predicate{column: col, paramIndex: p.plan.placeholders})
		p.plan.placeholders++
		if p.peek().kind == tkWord && isKeyword(p.peek().val, "AND") {
			p.next()
			continue
		}
		break
	}
	return nil
}
