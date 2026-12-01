package main

import "testing"

func TestParseArgsDefaults(t *testing.T) {
	opts, help, err := parseArgs(nil)
	if err != nil {
		t.Fatalf("parse defaults: %v", err)
	}
	if help {
		t.Fatal("default arguments requested help")
	}
	if opts.rulesPath != "testdata/rules/rules.json" {
		t.Fatalf("rules path = %q", opts.rulesPath)
	}
	if opts.casesPath != "testdata/evaluation/cases.json" {
		t.Fatalf("cases path = %q", opts.casesPath)
	}
	if opts.historyPath != "testdata/history/evaluations.jsonl" {
		t.Fatalf("history path = %q", opts.historyPath)
	}
}

func TestParseArgsOverrides(t *testing.T) {
	opts, help, err := parseArgs([]string{
		"-rules", "rules.json",
		"-cases=cases.json",
		"-history", "history.jsonl",
		"-report", "report.json",
	})
	if err != nil {
		t.Fatalf("parse overrides: %v", err)
	}
	if help {
		t.Fatal("overrides requested help")
	}
	if opts.rulesPath != "rules.json" ||
		opts.casesPath != "cases.json" ||
		opts.historyPath != "history.jsonl" ||
		opts.reportPath != "report.json" {
		t.Fatalf("options = %+v", opts)
	}
}

func TestParseArgsRejectsBadInput(t *testing.T) {
	if _, _, err := parseArgs([]string{"-unknown"}); err == nil {
		t.Fatal("unknown argument accepted")
	}
	if _, _, err := parseArgs([]string{"-rules"}); err == nil {
		t.Fatal("missing option value accepted")
	}
}

func TestParseArgsHelp(t *testing.T) {
	_, help, err := parseArgs([]string{"-help"})
	if err != nil {
		t.Fatalf("parse help: %v", err)
	}
	if !help {
		t.Fatal("help flag not recognized")
	}
}
