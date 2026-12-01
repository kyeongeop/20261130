package compiler

import (
	"testing"

	"ruleplatform/dsl"
)

func TestEmitRequiresString(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.amount > 1 {
    emit event.amount
  }
}`
	result := Compile(source, testSchema())
	findDiag(t, result.Diagnostics, CodeTypeError)
}

func TestInRequiresStringCollection(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.country in event.amount {
    emit "x"
  }
}`
	result := Compile(source, testSchema())
	findDiag(t, result.Diagnostics, CodeTypeError)
}

func TestEqualityTypeMismatch(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.amount == event.currency {
    emit "x"
  }
}`
	result := Compile(source, testSchema())
	findDiag(t, result.Diagnostics, CodeTypeError)
}

func TestFoldDivisionByZeroStaysUnknown(t *testing.T) {
	rule, errs := dsl.Parse("rule r uses \"payment_event\" { when 1 / 0 > 1 { emit \"x\" } }")
	if len(errs) != 0 {
		t.Fatalf("parse error: %+v", errs)
	}
	folded := fold(rule.When[0].Cond.(*dsl.BinaryExpr).Left)
	if folded.known {
		t.Fatalf("division by zero should not fold to a value: %+v", folded)
	}
}

func TestOpenRangeIsReachable(t *testing.T) {
	source := `rule ok uses "payment_event" {
  when event.amount > 100 and event.amount <= 200 {
    emit "valid window"
  }
}`
	result := Compile(source, testSchema())
	for _, diag := range result.Diagnostics {
		if diag.Code == CodeUnreachable {
			t.Fatalf("open inclusive window is reachable: %+v", diag)
		}
	}
	if !result.Successful() {
		t.Fatalf("unexpected diagnostics: %+v", result.Diagnostics)
	}
}

func TestEmptyBranchRejectedByParser(t *testing.T) {
	source := `rule bad uses "payment_event" {
  when event.amount > 1 {
  }
}`
	result := Compile(source, testSchema())
	if result.Successful() {
		t.Fatal("empty when branch should fail to compile")
	}
}
