package artifact

import "encoding/json"

// Position mirrors dsl.Pos without coupling stored artifacts to the parser.
type Position struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// Expr is the JSON form of a compiled expression.
type Expr struct {
	Kind     string   `json:"kind"`
	Pos      Position `json:"pos"`
	Operator string   `json:"operator,omitempty"`
	Value    any      `json:"value,omitempty"`
	Event    string   `json:"event,omitempty"`
	Field    string   `json:"field,omitempty"`
	Name     string   `json:"name,omitempty"`
	Left     *Expr    `json:"left,omitempty"`
	Right    *Expr    `json:"right,omitempty"`
	Inner    *Expr    `json:"inner,omitempty"`
}

// Stmt is the JSON form of a compiled statement.
type Stmt struct {
	Kind    string   `json:"kind"`
	Pos     Position `json:"pos"`
	Name    string   `json:"name,omitempty"`
	Init    *Expr    `json:"init,omitempty"`
	Message *Expr    `json:"message,omitempty"`
	Cond    *Expr    `json:"cond,omitempty"`
	Then    []Stmt   `json:"then,omitempty"`
	Else    []Stmt   `json:"else,omitempty"`
}

// Branch is one compiled when branch.
type Branch struct {
	Pos  Position `json:"pos"`
	Cond *Expr    `json:"cond"`
	Body []Stmt   `json:"body"`
}

// Variable records a let binding discovered during lowering.
type Variable struct {
	Name string   `json:"name"`
	Pos  Position `json:"pos"`
}

// Artifact is the durable, runnable output of a successful compilation.
type Artifact struct {
	Version   int        `json:"version"`
	RuleName  string     `json:"ruleName"`
	Schema    string     `json:"schema"`
	Branches  []Branch   `json:"branches"`
	Default   []Stmt     `json:"defaultBody,omitempty"`
	Variables []Variable `json:"variables"`
}

// Marshal serializes an artifact with stable indentation for storage.
func Marshal(art *Artifact) ([]byte, error) {
	return json.MarshalIndent(art, "", "  ")
}
