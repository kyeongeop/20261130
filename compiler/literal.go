package compiler

import "ruleplatform/dsl"

// literal is the folded value of a constant expression.
type literal struct {
	known bool
	kind  string // TypeNumber, TypeString or TypeBool
	num   float64
	text  string
	flag  bool
}

func numberLit(value float64) literal {
	return literal{known: true, kind: TypeNumber, num: value}
}

func stringLit(value string) literal {
	return literal{known: true, kind: TypeString, text: value}
}

func boolLit(value bool) literal {
	return literal{known: true, kind: TypeBool, flag: value}
}

func unknownLit() literal {
	return literal{}
}

// fold evaluates an expression that contains only literals and constant
// arithmetic/logical operators. Any field or variable yields unknown.
func fold(expr dsl.Expr) literal {
	switch e := expr.(type) {
	case *dsl.LiteralExpr:
		switch e.Kind {
		case dsl.NUMBER:
			return numberLit(e.Num)
		case dsl.STRING:
			return stringLit(e.Text)
		case dsl.BOOL:
			return boolLit(e.Bool)
		}
		return unknownLit()
	case *dsl.UnaryExpr:
		inner := fold(e.Value)
		if !inner.known {
			return unknownLit()
		}
		switch e.Operator {
		case "-":
			if inner.kind == TypeNumber {
				return numberLit(-inner.num)
			}
		case "not":
			if inner.kind == TypeBool {
				return boolLit(!inner.flag)
			}
		}
		return unknownLit()
	case *dsl.BinaryExpr:
		return foldBinary(e)
	default:
		return unknownLit()
	}
}

func foldBinary(expr *dsl.BinaryExpr) literal {
	switch expr.Operator {
	case "and":
		return foldLogical(expr, true)
	case "or":
		return foldLogical(expr, false)
	}
	left := fold(expr.Left)
	right := fold(expr.Right)
	if !left.known || !right.known {
		return unknownLit()
	}
	switch expr.Operator {
	case "+", "-", "*", "/":
		if left.kind != TypeNumber || right.kind != TypeNumber {
			return unknownLit()
		}
		if expr.Operator == "/" && right.num == 0 {
			return unknownLit()
		}
		return numberLit(applyArith(expr.Operator, left.num, right.num))
	case ">", ">=", "<", "<=", "==", "!=":
		return boolLit(compareValues(expr.Operator, left, right))
	default:
		return unknownLit()
	}
}

func foldLogical(expr *dsl.BinaryExpr, isAnd bool) literal {
	left := fold(expr.Left)
	right := fold(expr.Right)
	if left.known && left.kind == TypeBool {
		if isAnd && !left.flag {
			return boolLit(false)
		}
		if !isAnd && left.flag {
			return boolLit(true)
		}
	}
	if right.known && right.kind == TypeBool {
		if isAnd && !right.flag {
			return boolLit(false)
		}
		if !isAnd && right.flag {
			return boolLit(true)
		}
	}
	if left.known && right.known && left.kind == TypeBool && right.kind == TypeBool {
		if isAnd {
			return boolLit(left.flag && right.flag)
		}
		return boolLit(left.flag || right.flag)
	}
	return unknownLit()
}

func applyArith(op string, left, right float64) float64 {
	switch op {
	case "+":
		return left + right
	case "-":
		return left - right
	case "*":
		return left * right
	case "/":
		return left / right
	default:
		return 0
	}
}

func compareValues(op string, left, right literal) bool {
	if left.kind != right.kind {
		return op == "!="
	}
	switch left.kind {
	case TypeNumber:
		return compareOrdered(op, left.num, right.num)
	case TypeString:
		switch op {
		case "==":
			return left.text == right.text
		case "!=":
			return left.text != right.text
		default:
			return false
		}
	case TypeBool:
		return compareEquals(op, left.flag == right.flag)
	default:
		return false
	}
}

func compareOrdered(op string, left, right float64) bool {
	switch op {
	case ">":
		return left > right
	case ">=":
		return left >= right
	case "<":
		return left < right
	case "<=":
		return left <= right
	case "==":
		return left == right
	case "!=":
		return left != right
	default:
		return false
	}
}

func compareEquals(op string, equal bool) bool {
	if op == "==" {
		return equal
	}
	if op == "!=" {
		return !equal
	}
	return false
}
