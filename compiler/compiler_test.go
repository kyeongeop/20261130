package compiler

import (
	"testing"

	"ruleplatform/dsl"
)

func testSchema() *Schema {
	return &Schema{
		Name: "payment_event",
		Fields: []Field{
			{Name: "amount", Type: TypeNumber},
			{Name: "currency", Type: TypeString},
			{Name: "country", Type: TypeString},
			{Name: "is_guest", Type: TypeBool},
		},
	}
}

func findDiag(t *testing.T, diags Diagnostics, code string) Diagnostic {
	t.Helper()
	for _, diag := range diags {
		if diag.Code == code {
			return diag
		}
	}
	t.Fatalf("diagnostic %s not found in %+v", code, diags)
	return Diagnostic{}
}

func TestCompileValidRule(t *testing.T) {
	source := `rule ok uses "payment_event" {
  when event.amount > 1000 and event.country in "US|SG" {
    let doubled = event.amount * 2
    if event.is_guest == true {
      emit "guest payment"
      return
    } else {
      emit "registered payment"
    }
  }
}`
	result := Compile(source, testSchema())
	if !result.Successful() {
		t.Fatalf("expected success, got %+v", result.Diagnostics)
	}
	if result.Artifact.RuleName != "ok" || len(result.Artifact.Branches) != 1 {
		t.Fatalf("unexpected artifact: %+v", result.Artifact)
	}
}

func TestSyntaxError(t *testing.T) {
	source := "rule broken {\n  when event.amount > {\n    emit \"x\"\n  }\n}"
	result := Compile(source, testSchema())
	diag := findDiag(t, result.Diagnostics, CodeSyntax)
	if diag.Line != 2 || diag.Col != 23 {
		t.Fatalf("syntax diag position = %d:%d", diag.Line, diag.Col)
	}
	if result.Artifact != nil {
		t.Fatal("failed compilation must not produce an artifact")
	}
}

func TestTypeError(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.amount + event.currency > 100 {
    emit "x"
  }
}`
	result := Compile(source, testSchema())
	diag := findDiag(t, result.Diagnostics, CodeTypeError)
	if diag.Line != 2 || diag.Col != 8 {
		t.Fatalf("type diag position = %d:%d, want 2:8", diag.Line, diag.Col)
	}
}

func TestUnknownFieldAndVariable(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.amount > score {
    let risk = event.missing * 2
    emit "x"
  }
}`
	result := Compile(source, testSchema())
	variable := findDiag(t, result.Diagnostics, CodeUnknownVar)
	if variable.Col != 23 {
		t.Fatalf("variable diag col = %d, want 23", variable.Col)
	}
	field := findDiag(t, result.Diagnostics, CodeUnknownField)
	if field.Line != 3 {
		t.Fatalf("field diag line = %d, want 3", field.Line)
	}
}

func TestRedeclaredVariable(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.amount > 1 {
    let risk = event.amount
    let risk = event.amount * 2
    emit "x"
  }
}`
	result := Compile(source, testSchema())
	findDiag(t, result.Diagnostics, CodeRedeclared)
}

func TestUnreachableConditions(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.amount > 100 and event.amount < 50 {
    emit "window"
  }
  when false {
    emit "constant"
  }
  when event.amount > 10 {
    return
    emit "dead"
  }
}`
	result := Compile(source, testSchema())
	unreachable := 0
	for _, diag := range result.Diagnostics {
		if diag.Code == CodeUnreachable {
			unreachable++
		}
	}
	if unreachable < 3 {
		t.Fatalf("expected >=3 unreachable diagnostics, got %d: %+v",
			unreachable, result.Diagnostics)
	}
}

func TestConstantFolding(t *testing.T) {
	if got := fold(mustParseExpr(t, "1 + 2 * 3")); !got.known || got.num != 7 {
		t.Fatalf("fold result = %+v, want 7", got)
	}
	if got := fold(mustParseExpr(t, "not (1 > 2)")); !got.known || !got.flag {
		t.Fatalf("fold boolean = %+v, want true", got)
	}
}

func TestTautologyHidesLaterBranch(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when true {
    emit "always"
  }
  when event.amount > 10 {
    emit "unreachable"
  }
}`
	result := Compile(source, testSchema())
	count := 0
	for _, diag := range result.Diagnostics {
		if diag.Code == CodeUnreachable {
			count++
		}
	}
	if count < 2 {
		t.Fatalf("expected tautology and hidden branch diagnostics, got %+v", result.Diagnostics)
	}
}

func mustParseExpr(t *testing.T, source string) dsl.Expr {
	t.Helper()
	tokens := dsl.Lex("rule r uses \"payment_event\" { when " + source + " { emit \"x\" } }")
	_ = tokens
	rule, errs := dsl.Parse("rule r uses \"payment_event\" { when " + source + " { emit \"x\" } }")
	if len(errs) != 0 {
		t.Fatalf("parse error: %+v", errs)
	}
	return rule.When[0].Cond
}

func TestMissingSchema(t *testing.T) {
	result := Compile("rule r { when event.amount > 1 { emit \"x\" } }", nil)
	findDiag(t, result.Diagnostics, CodeSchema)
}
