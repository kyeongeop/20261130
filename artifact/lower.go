package artifact

import "ruleplatform/dsl"

// Lower converts a validated AST into the serializable artifact shape.
func Lower(rule *dsl.Rule, version int) *Artifact {
	out := &Artifact{
		Version:  version,
		RuleName: rule.Name,
		Schema:   rule.Schema,
		Branches: make([]Branch, 0, len(rule.When)),
		Default:  lowerStmts(rule.Default),
	}
	variables := map[string]Variable{}
	for index := range rule.When {
		branch := &rule.When[index]
		out.Branches = append(out.Branches, Branch{
			Pos:  lowerPos(branch.Pos),
			Cond: lowerExpr(branch.Cond),
			Body: lowerStmts(branch.Body),
		})
		collectVariables(branch.Body, variables)
	}
	collectVariables(rule.Default, variables)
	out.Variables = make([]Variable, 0, len(variables))
	for name, variable := range variables {
		variable.Name = name
		out.Variables = append(out.Variables, variable)
	}
	return out
}

func collectVariables(stmts []dsl.Stmt, out map[string]Variable) {
	for _, stmt := range stmts {
		let, ok := stmt.(*dsl.LetStmt)
		if !ok {
			continue
		}
		out[let.Name] = Variable{Name: let.Name, Pos: lowerPos(let.Pos)}
	}
}

func lowerStmts(stmts []dsl.Stmt) []Stmt {
	out := make([]Stmt, 0, len(stmts))
	for _, stmt := range stmts {
		out = append(out, lowerStmt(stmt))
	}
	return out
}

func lowerStmt(stmt dsl.Stmt) Stmt {
	switch s := stmt.(type) {
	case *dsl.LetStmt:
		return Stmt{Kind: "let", Pos: lowerPos(s.Pos), Name: s.Name, Init: lowerExpr(s.Init)}
	case *dsl.EmitStmt:
		return Stmt{Kind: "emit", Pos: lowerPos(s.Pos), Message: lowerExpr(s.Message)}
	case *dsl.ReturnStmt:
		return Stmt{Kind: "return", Pos: lowerPos(s.Pos), Message: lowerExprOrNil(s.Message)}
	case *dsl.IfStmt:
		lowered := Stmt{Kind: "if", Pos: lowerPos(s.Pos), Cond: lowerExpr(s.Cond),
			Then: lowerStmts(s.Then)}
		if s.Else != nil {
			lowered.Else = lowerStmts(s.Else)
		}
		return lowered
	default:
		return Stmt{Kind: "unknown", Pos: lowerPos(stmt.Position())}
	}
}

func lowerExprOrNil(expr dsl.Expr) *Expr {
	if expr == nil {
		return nil
	}
	return lowerExpr(expr)
}

func lowerExpr(expr dsl.Expr) *Expr {
	switch e := expr.(type) {
	case *dsl.LiteralExpr:
		return lowerLiteral(e)
	case *dsl.FieldExpr:
		return &Expr{Kind: "field", Pos: lowerPos(e.Pos), Event: e.Event, Field: e.Name}
	case *dsl.IdentExpr:
		return &Expr{Kind: "variable", Pos: lowerPos(e.Pos), Name: e.Name}
	case *dsl.UnaryExpr:
		return &Expr{Kind: "unary", Pos: lowerPos(e.Pos), Operator: e.Operator,
			Inner: lowerExpr(e.Value)}
	case *dsl.BinaryExpr:
		return &Expr{Kind: "binary", Pos: lowerPos(e.Pos), Operator: e.Operator,
			Left: lowerExpr(e.Left), Right: lowerExpr(e.Right)}
	default:
		return &Expr{Kind: "unknown", Pos: lowerPos(expr.Position())}
	}
}

func lowerLiteral(expr *dsl.LiteralExpr) *Expr {
	lowered := &Expr{Kind: "literal", Pos: lowerPos(expr.Pos)}
	switch expr.Kind {
	case dsl.NUMBER:
		lowered.Value = expr.Num
	case dsl.STRING:
		lowered.Value = expr.Text
	case dsl.BOOL:
		lowered.Value = expr.Bool
	}
	return lowered
}

func lowerPos(pos dsl.Pos) Position {
	return Position{Line: pos.Line, Col: pos.Col}
}
