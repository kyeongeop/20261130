package dsl

import "fmt"

// Pos points at a rune inside the rule source. Lines and columns are
// 1-based so the values can be shown directly to rule authors.
type Pos struct {
	Offset int `json:"offset"`
	Line   int `json:"line"`
	Col    int `json:"col"`
}

func (p Pos) String() string {
	return fmt.Sprintf("%d:%d", p.Line, p.Col)
}

// node is embedded by every AST node and records its source span.
type node struct {
	Pos Pos
	End Pos
}

func (n node) Position() Pos { return n.Pos }
