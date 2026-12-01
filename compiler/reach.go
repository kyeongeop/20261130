package compiler

import (
	"fmt"

	"ruleplatform/dsl"
)

// bound is one constant constraint attached to a field or variable.
type bound struct {
	op       string
	value    float64
	position dsl.Pos
}

type reachability struct {
	diags *Diagnostics
}

// CheckReachability reports impossible conditions and statements that can
// never execute because an earlier terminal always leaves the block first.
func CheckReachability(rule *dsl.Rule) Diagnostics {
	diags := Diagnostics{}
	analysis := &reachability{diags: &diags}
	tautologySeen := false
	for branchIndex := range rule.When {
		branch := &rule.When[branchIndex]
		if tautologySeen {
			analysis.diags.add(CodeUnreachable, SeverityError, branch.Pos.Line, branch.Pos.Col,
				"when branch is unreachable because an earlier condition is always true")
		}
		analysis.analyzeCondition(branch.Cond, "when condition")
		if folded := fold(branch.Cond); folded.known && folded.kind == TypeBool && folded.flag {
			tautologySeen = true
		}
		analysis.analyzeBlock(branch.Body)
	}
	analysis.analyzeBlock(rule.Default)
	return diags
}

func (r *reachability) analyzeCondition(expr dsl.Expr, label string) {
	if folded := fold(expr); folded.known && folded.kind == TypeBool {
		if !folded.flag {
			r.diags.add(CodeUnreachable, SeverityError, expr.Position().Line, expr.Position().Col,
				"%s is always false, so this branch is unreachable", label)
			return
		}
		r.diags.add(CodeUnreachable, SeverityError, expr.Position().Line, expr.Position().Col,
			"%s is always true; every branch that follows is unreachable", label)
		return
	}
	constraints := map[string][]bound{}
	r.collect(expr, constraints)
	r.detectContradictions(constraints)
}

// collect records flat conjunctive constraints; nested or/parenthesized
// branches are folded separately when they are fully constant.
func (r *reachability) collect(expr dsl.Expr, out map[string][]bound) {
	switch e := expr.(type) {
	case *dsl.BinaryExpr:
		switch e.Operator {
		case "and":
			r.collect(e.Left, out)
			r.collect(e.Right, out)
		case ">", ">=", "<", "<=", "==", "!=":
			if key, value, ok := numericKey(e.Left, e.Right); ok {
				out[key] = append(out[key], bound{
					op:       e.Operator,
					value:    value,
					position: e.Pos,
				})
			}
			if key, value, ok := numericKey(e.Right, e.Left); ok {
				out[key] = append(out[key], bound{
					op:       invertOp(e.Operator),
					value:    value,
					position: e.Pos,
				})
			}
		default:
			// or and in cannot contribute sound conjunctive bounds.
		}
	case *dsl.UnaryExpr:
		if e.Operator == "not" {
			if folded := fold(e.Value); folded.known && folded.kind == TypeBool {
				if !folded.flag {
					r.diags.add(CodeUnreachable, SeverityError, expr.Position().Line,
						expr.Position().Col, "condition is always false, so this branch is unreachable")
				}
			}
		}
	}
}

// numericKey only accepts constraints whose left side is a field/variable
// and whose right side folds to a number.
func numericKey(left, right dsl.Expr) (string, float64, bool) {
	key, ok := referenceKey(left)
	if !ok {
		return "", 0, false
	}
	folded := fold(right)
	if !folded.known || folded.kind != TypeNumber {
		return "", 0, false
	}
	return key, folded.num, true
}

func referenceKey(expr dsl.Expr) (string, bool) {
	switch e := expr.(type) {
	case *dsl.FieldExpr:
		return "event." + e.Name, true
	case *dsl.IdentExpr:
		return "var:" + e.Name, true
	default:
		return "", false
	}
}

func invertOp(op string) string {
	switch op {
	case ">":
		return "<"
	case ">=":
		return "<="
	case "<":
		return ">"
	case "<=":
		return ">="
	case "==":
		return "=="
	case "!=":
		return "!="
	default:
		return op
	}
}

func (r *reachability) detectContradictions(constraints map[string][]bound) {
	for key, bounds := range constraints {
		var lower, upper bound
		hasLower, hasUpper := false, false
		equals := map[float64]dsl.Pos{}
		notEquals := map[float64]dsl.Pos{}
		for _, item := range bounds {
			switch item.op {
			case ">", ">=":
				if !hasLower || item.value > lower.value ||
					(item.value == lower.value && item.op == ">") {
					lower, hasLower = item, true
				}
			case "<", "<=":
				if !hasUpper || item.value < upper.value ||
					(item.value == upper.value && item.op == "<") {
					upper, hasUpper = item, true
				}
			case "==":
				equals[item.value] = item.position
			case "!=":
				notEquals[item.value] = item.position
			}
		}
		r.reportRangeConflict(key, lower, hasLower, upper, hasUpper)
		r.reportEqualityConflicts(key, equals, notEquals)
		r.reportEqualityRangeConflicts(key, equals, lower, hasLower, upper, hasUpper)
	}
}

func (r *reachability) reportEqualityRangeConflicts(key string, equals map[float64]dsl.Pos,
	lower bound, hasLower bool, upper bound, hasUpper bool) {
	for value, pos := range equals {
		if hasLower && !satisfiesLower(value, lower) {
			r.diags.add(CodeUnreachable, SeverityError, pos.Line, pos.Col,
				"%s is fixed at %s but another constraint requires %s %s",
				key, formatNumber(value), key, lower.op)
			return
		}
		if hasUpper && !satisfiesUpper(value, upper) {
			r.diags.add(CodeUnreachable, SeverityError, pos.Line, pos.Col,
				"%s is fixed at %s but another constraint requires %s %s",
				key, formatNumber(value), key, upper.op)
			return
		}
	}
}

func satisfiesLower(value float64, lower bound) bool {
	if lower.op == ">" {
		return value > lower.value
	}
	return value >= lower.value
}

func satisfiesUpper(value float64, upper bound) bool {
	if upper.op == "<" {
		return value < upper.value
	}
	return value <= upper.value
}

func (r *reachability) reportRangeConflict(key string, lower bound, hasLower bool,
	upper bound, hasUpper bool) {
	if !hasLower || !hasUpper {
		return
	}
	impossible := false
	switch {
	case lower.value > upper.value:
		impossible = true
	case lower.value == upper.value && (lower.op == ">" || upper.op == "<"):
		impossible = true
	}
	if impossible {
		r.diags.add(CodeUnreachable, SeverityError, upper.position.Line, upper.position.Col,
			"constraints on %s require value %s %s and value %s %s, leaving no possible value",
			key, lower.op, formatNumber(lower.value), upper.op, formatNumber(upper.value))
	}
}

func (r *reachability) reportEqualityConflicts(key string, equals, notEquals map[float64]dsl.Pos) {
	if len(equals) > 1 {
		values := mapKeys(equals)
		first, second := values[0], values[1]
		pos := equals[second]
		r.diags.add(CodeUnreachable, SeverityError, pos.Line, pos.Col,
			"%s cannot equal both %s and %s", key, formatNumber(first), formatNumber(second))
	}
	for value := range equals {
		if conflict, ok := notEquals[value]; ok {
			r.diags.add(CodeUnreachable, SeverityError, conflict.Line, conflict.Col,
				"%s is required to equal and not equal %s at the same time",
				key, formatNumber(value))
		}
	}
}

// analyzeBlock walks statements while remembering whether a terminal has
// already made the remaining statements unreachable.
func (r *reachability) analyzeBlock(stmts []dsl.Stmt) {
	terminal := false
	for _, stmt := range stmts {
		if terminal {
			r.reportDeadStatement(stmt)
			continue
		}
		if r.analyzeStmt(stmt) {
			terminal = true
		}
	}
}

func (r *reachability) analyzeStmt(stmt dsl.Stmt) bool {
	switch s := stmt.(type) {
	case *dsl.EmitStmt:
		return false
	case *dsl.ReturnStmt:
		return true
	case *dsl.LetStmt:
		return false
	case *dsl.IfStmt:
		if folded := fold(s.Cond); folded.known && folded.kind == TypeBool {
			if !folded.flag {
				r.diags.add(CodeUnreachable, SeverityError, s.Cond.Position().Line,
					s.Cond.Position().Col, "if condition is always false, so the then branch is unreachable")
			} else {
				r.diags.add(CodeUnreachable, SeverityError, s.Cond.Position().Line,
					s.Cond.Position().Col, "if condition is always true, so the else branch is unreachable")
			}
		} else {
			constraints := map[string][]bound{}
			r.collect(s.Cond, constraints)
			r.detectContradictions(constraints)
		}
		r.analyzeBlock(s.Then)
		if s.Else != nil {
			r.analyzeBlock(s.Else)
			return r.alwaysTerminates(s.Then) && r.alwaysTerminates(s.Else)
		}
		return false
	default:
		return false
	}
}

func (r *reachability) alwaysTerminates(stmts []dsl.Stmt) bool {
	for _, stmt := range stmts {
		if _, ok := stmt.(*dsl.ReturnStmt); ok {
			return true
		}
	}
	return false
}

func (r *reachability) reportDeadStatement(stmt dsl.Stmt) {
	pos := stmt.Position()
	r.diags.add(CodeUnreachable, SeverityError, pos.Line, pos.Col,
		"statement is unreachable because a previous return always leaves the block")
}

func mapKeys(values map[float64]dsl.Pos) []float64 {
	keys := make([]float64, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func formatNumber(value float64) string {
	return fmt.Sprintf("%g", value)
}
