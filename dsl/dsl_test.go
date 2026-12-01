package dsl

import "testing"

func TestLexPositions(t *testing.T) {
	tokens := Lex("rule x {\n  when event.amount > 1 # hi\n}")
	if got := tokens[0].Pos; got.Line != 1 || got.Col != 1 {
		t.Fatalf("first token position = %v, want 1:1", got)
	}
	field := findToken(tokens, "amount")
	if field.Pos.Line != 2 || field.Pos.Col != 14 {
		t.Fatalf("amount position = %v, want 2:14", field.Pos)
	}
	number := findToken(tokens, "1")
	if number.Kind != NUMBER || number.Pos.Line != 2 {
		t.Fatalf("number token = %+v", number)
	}
}

func TestLexIllegalCharacter(t *testing.T) {
	tokens := Lex("when @x")
	var illegal *Token
	for index := range tokens {
		if tokens[index].Kind == ILLEGAL {
			illegal = &tokens[index]
			break
		}
	}
	if illegal == nil {
		t.Fatal("expected ILLEGAL token for @")
	}
	if illegal.Pos.Col != 6 {
		t.Fatalf("illegal col = %d, want 6", illegal.Pos.Col)
	}
}

func TestParseValidRule(t *testing.T) {
	source := `rule demo uses "payment_event" {
  when event.amount > 10 {
    let doubled = event.amount * 2
    if event.is_guest == true {
      emit "guest"
      return
    } else {
      emit "known"
    }
  }
}`
	rule, errs := Parse(source)
	if len(errs) != 0 {
		t.Fatalf("unexpected parse errors: %+v", errs)
	}
	if rule.Name != "demo" || rule.Schema != "payment_event" {
		t.Fatalf("rule header = %+v", rule)
	}
	if len(rule.When) != 1 || len(rule.When[0].Body) != 2 {
		t.Fatalf("unexpected branch shape: %+v", rule.When)
	}
}

func TestParseSyntaxErrorPosition(t *testing.T) {
	_, errs := Parse("rule broken {\n  when event.amount > {\n    emit \"x\"\n  }\n}")
	if len(errs) == 0 {
		t.Fatal("expected a syntax error")
	}
	first := errs[0]
	if first.Pos.Line != 2 || first.Pos.Col != 23 {
		t.Fatalf("syntax error at %v, want 2:23", first.Pos)
	}
}

func TestParseRecoversFromMalformedInput(t *testing.T) {
	cases := []string{
		"rule r { when @ { emit \"x\" } }",
		"rule r {\n  when event.amount > 100 {\n    emit \"unterminated\n  }\n}",
		"rule r { when (event.amount > 1 { emit \"x\" } }",
		"",
	}
	for _, source := range cases {
		rule, errs := Parse(source)
		if rule == nil {
			t.Fatalf("parser returned nil rule for %q", source)
		}
		if len(errs) == 0 && source != "" {
			t.Fatalf("expected parse error for %q", source)
		}
		for _, parseErr := range errs {
			if parseErr.Pos.Line < 1 || parseErr.Pos.Col < 1 {
				t.Fatalf("invalid position in error for %q: %+v", source, parseErr)
			}
		}
	}
}

func findToken(tokens []Token, lit string) Token {
	for _, tok := range tokens {
		if tok.Lit == lit {
			return tok
		}
	}
	return Token{}
}
