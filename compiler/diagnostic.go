package compiler

import "fmt"

// Severity marks whether a diagnostic blocks artifact production.
type Severity string

const (
	SeverityError Severity = "error"
	SeverityWarn  Severity = "warning"
)

// Diagnostic describes one rule problem with a stable code and the exact
// source position so the UI can place the cursor on the offending token.
type Diagnostic struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Line     int      `json:"line"`
	Col      int      `json:"col"`
}

func (d Diagnostic) Error() string {
	return fmt.Sprintf("%s [%s] %d:%d %s", d.Severity, d.Code, d.Line, d.Col, d.Message)
}

// Diagnostics is the ordered list produced by one compilation.
type Diagnostics []Diagnostic

func (list Diagnostics) HasErrors() bool {
	for _, diag := range list {
		if diag.Severity == SeverityError {
			return true
		}
	}
	return false
}

func (list Diagnostics) Error() string {
	if len(list) == 0 {
		return ""
	}
	return list[0].Error()

}

func (list *Diagnostics) add(code string, severity Severity, line, col int, format string, args ...any) {
	*list = append(*list, Diagnostic{
		Code:     code,
		Severity: severity,
		Message:  fmt.Sprintf(format, args...),
		Line:     line,
		Col:      col,
	})
}
