package compiler

import (
	"ruleplatform/dsl"
)

// Diagnostic codes produced by semantic analysis.
const (
	CodeSyntax       = "E100"
	CodeUnknownField = "E200"
	CodeTypeError    = "E201"
	CodeUnknownVar   = "E300"
	CodeRedeclared   = "E301"
	CodeUnreachable  = "E400"
	CodeSchema       = "E500"
)

type checker struct {
	schema *Schema
	diags  *Diagnostics
	scope  map[string]string // variable name -> inferred DSL type
}

// Check runs field-type and variable-reference analysis over a parsed rule.
func Check(rule *dsl.Rule, schema *Schema) Diagnostics {
	diags := Diagnostics{}
	c := &checker{schema: schema, diags: &diags, scope: map[string]string{}}
	c.checkRule(rule)
	return diags
}

func (c *checker) checkRule(rule *dsl.Rule) {
	for branchIndex := range rule.When {
		branch := &rule.When[branchIndex]
		branchScope := c.branchScope()
		condType := branchScope.checkExpr(branch.Cond)
		if condType != TypeBool && condType != TypeUnknown {
			c.diags.add(CodeTypeError, SeverityError, branch.Cond.Position().Line,
				branch.Cond.Position().Col, "when condition must be bool, got %s", condType)
		}
		branchScope.checkStmts(branch.Body)
	}
	c.checkStmts(rule.Default)
}

// branchScope copies the current bindings so nested branches stay independent.
func (c *checker) branchScope() *checker {
	scope := map[string]string{}
	for name, typ := range c.scope {
		scope[name] = typ
	}
	return &checker{schema: c.schema, diags: c.diags, scope: scope}
}

func (c *checker) checkStmts(stmts []dsl.Stmt) {
	for _, stmt := range stmts {
		c.checkStmt(stmt)
	}
}

func (c *checker) checkStmt(stmt dsl.Stmt) {
	switch s := stmt.(type) {
	case *dsl.LetStmt:
		initType := c.checkExpr(s.Init)
		if _, exists := c.scope[s.Name]; exists {
			c.diags.add(CodeRedeclared, SeverityError, s.Pos.Line, s.Pos.Col,
				"variable %q is already declared in this scope", s.Name)
		}
		if isFieldName(s.Name) {
			c.diags.add(CodeRedeclared, SeverityError, s.Pos.Line, s.Pos.Col,
				"variable name %q shadows a reserved event reference", s.Name)
		}
		c.scope[s.Name] = initType
	case *dsl.EmitStmt:
		if typ := c.checkExpr(s.Message); typ != TypeString && typ != TypeUnknown {
			c.diags.add(CodeTypeError, SeverityError, s.Message.Position().Line,
				s.Message.Position().Col, "emit message must be string, got %s", typ)
		}
	case *dsl.ReturnStmt:
		if s.Message != nil {
			c.checkExpr(s.Message)
		}
	case *dsl.IfStmt:
		if typ := c.checkExpr(s.Cond); typ != TypeBool && typ != TypeUnknown {
			c.diags.add(CodeTypeError, SeverityError, s.Cond.Position().Line,
				s.Cond.Position().Col, "if condition must be bool, got %s", typ)
		}
		nested := c.branchScope()
		nested.checkStmts(s.Then)
		if s.Else != nil {
			other := c.branchScope()
			other.checkStmts(s.Else)
		}
	}
}

func isFieldName(name string) bool {
	return name == "event"
}

func (c *checker) checkExpr(expr dsl.Expr) string {
	switch e := expr.(type) {
	case *dsl.LiteralExpr:
		return literalType(e)
	case *dsl.FieldExpr:
		return c.checkField(e)
	case *dsl.IdentExpr:
		return c.checkIdent(e)
	case *dsl.UnaryExpr:
		return c.checkUnary(e)
	case *dsl.BinaryExpr:
		return c.checkBinary(e)
	default:
		return TypeUnknown
	}
}

func literalType(expr *dsl.LiteralExpr) string {
	switch expr.Kind {
	case dsl.NUMBER:
		return TypeNumber
	case dsl.STRING:
		return TypeString
	case dsl.BOOL:
		return TypeBool
	default:
		return TypeUnknown
	}
}

func (c *checker) checkField(expr *dsl.FieldExpr) string {
	if expr.Event != "event" {
		c.diags.add(CodeUnknownField, SeverityError, expr.Pos.Line, expr.Pos.Col,
			"unknown receiver %q: only event.field references are supported", expr.Event)
		return TypeUnknown
	}
	field, ok := c.schema.Lookup(expr.Name)
	if !ok {
		c.diags.add(CodeUnknownField, SeverityError, expr.Pos.Line, expr.Pos.Col,
			"event field %q does not exist in schema %q", expr.Name, c.schema.Name)
		return TypeUnknown
	}
	return field.Type
}

func (c *checker) checkIdent(expr *dsl.IdentExpr) string {
	typ, ok := c.scope[expr.Name]
	if !ok {
		c.diags.add(CodeUnknownVar, SeverityError, expr.Pos.Line, expr.Pos.Col,
			"variable %q is used before being declared by let", expr.Name)
		return TypeUnknown
	}
	return typ
}

func (c *checker) checkUnary(expr *dsl.UnaryExpr) string {
	inner := c.checkExpr(expr.Value)
	switch expr.Operator {
	case "not":
		if inner != TypeBool && inner != TypeUnknown {
			c.typeError(expr.Pos, "operator not requires bool, got %s", inner)
		}
		return TypeBool
	case "-":
		if inner != TypeNumber && inner != TypeUnknown {
			c.typeError(expr.Pos, "unary - requires number, got %s", inner)
		}
		return TypeNumber
	default:
		return TypeUnknown
	}
}

func (c *checker) checkBinary(expr *dsl.BinaryExpr) string {
	if expr.Operator == "and" || expr.Operator == "or" {
		left := c.checkExpr(expr.Left)
		right := c.checkExpr(expr.Right)
		if left != TypeBool && left != TypeUnknown {
			c.typeError(expr.Left.Position(), "operator %s requires bool operands, got %s",
				expr.Operator, left)
		}
		if right != TypeBool && right != TypeUnknown {
			c.typeError(expr.Right.Position(), "operator %s requires bool operands, got %s",
				expr.Operator, right)
		}
		return TypeBool
	}
	left := c.checkExpr(expr.Left)
	right := c.checkExpr(expr.Right)
	switch expr.Operator {
	case "+", "-", "*", "/":
		if left != TypeNumber || right != TypeNumber {
			c.typeError(expr.Pos, "operator %s requires two numbers, got %s and %s",
				expr.Operator, left, right)
		}
		return TypeNumber
	case ">", ">=", "<", "<=":
		if left != TypeNumber || right != TypeNumber {
			c.typeError(expr.Pos, "operator %s requires two numbers, got %s and %s",
				expr.Operator, left, right)
		}
		return TypeBool
	case "==", "!=":
		if !compatible(left, right) {
			c.typeError(expr.Pos, "operator %s requires matching types, got %s and %s",
				expr.Operator, left, right)
		}
		return TypeBool
	case "in":
		if left == TypeUnknown || right == TypeUnknown {
			return TypeBool
		}
		if right != TypeString {
			c.typeError(expr.Pos, "operator in requires a string collection on the right, got %s", right)
		}
		return TypeBool
	default:
		c.typeError(expr.Pos, "unknown operator %q", expr.Operator)
		return TypeUnknown
	}
}

func (c *checker) typeError(pos dsl.Pos, format string, args ...any) {
	c.diags.add(CodeTypeError, SeverityError, pos.Line, pos.Col, format, args...)
}

func compatible(left, right string) bool {
	if left == TypeUnknown || right == TypeUnknown {
		return true
	}
	return left == right
}
