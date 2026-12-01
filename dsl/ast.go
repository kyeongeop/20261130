package dsl

// Expr is any expression producing a value.
type Expr interface {
	Position() Pos
	exprNode()
}

// Stmt is a statement appearing inside a rule, when branch or if branch.
type Stmt interface {
	Position() Pos
	stmtNode()
}

// LiteralExpr is a number, string or boolean literal.
type LiteralExpr struct {
	node
	Kind TokenKind // NUMBER, STRING or BOOL
	Raw  string
	Num  float64 // populated for NUMBER
	Text string  // decoded value for STRING
	Bool bool    // populated for BOOL
}

// FieldExpr references an event field, written as event.field.
type FieldExpr struct {
	node
	Event string
	Name  string
}

// IdentExpr references a variable declared by let.
type IdentExpr struct {
	node
	Name string
}

// UnaryExpr covers "-x" and "not x".
type UnaryExpr struct {
	node
	Operator string
	Value    Expr
}

// BinaryExpr covers arithmetic, comparison and logical operators.
type BinaryExpr struct {
	node
	Operator string
	Left     Expr
	Right    Expr
}

// LetStmt binds a variable to an expression: let name = expr.
type LetStmt struct {
	node
	Name string
	Init Expr
}

// EmitStmt produces an alert with a message expression.
type EmitStmt struct {
	node
	Message Expr
}

// ReturnStmt ends a rule branch with an optional message expression.
type ReturnStmt struct {
	node
	Message Expr // nil for a bare return
}

// IfStmt is a conditional block with an optional else branch.
type IfStmt struct {
	node
	Cond Expr
	Then []Stmt
	Else []Stmt // nil when there is no else branch
}

// WhenBranch is one `when cond { ... }` branch of a rule.
type WhenBranch struct {
	node
	Cond Expr
	Body []Stmt
}

// Rule is the parsed root of a rule document.
type Rule struct {
	node
	Name    string
	Schema  string
	When    []WhenBranch
	Default []Stmt
}

func (*LiteralExpr) exprNode() {}
func (*FieldExpr) exprNode()   {}
func (*IdentExpr) exprNode()   {}
func (*UnaryExpr) exprNode()   {}
func (*BinaryExpr) exprNode()  {}

func (*LetStmt) stmtNode()    {}
func (*EmitStmt) stmtNode()   {}
func (*ReturnStmt) stmtNode() {}
func (*IfStmt) stmtNode()     {}
