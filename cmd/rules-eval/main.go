package main

import (
	"encoding/json"
	"os"

	"logredaction/internal/evaluation"
	"logredaction/internal/redaction"
)

type options struct {
	rulesPath   string
	casesPath   string
	historyPath string
	reportPath  string
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	opts, help, err := parseArgs(args)
	if err != nil {
		writeError(err.Error())
		return 2
	}
	if help {
		os.Stdout.WriteString(usage())
		return 0
	}

	rules, err := redaction.LoadRuleSet(opts.rulesPath)
	if err != nil {
		writeError("load rules: " + err.Error())
		return 2
	}
	cases, err := evaluation.LoadCaseSet(opts.casesPath)
	if err != nil {
		writeError("load cases: " + err.Error())
		return 2
	}
	if err := cases.ValidateAgainstRules(rules); err != nil {
		writeError("validate cases: " + err.Error())
		return 2
	}

	report := evaluation.Evaluate(rules, cases)
	record, err := evaluation.AppendHistory(opts.historyPath, evaluation.RecordReport(report))
	if err != nil {
		writeError("append history: " + err.Error())
		return 2
	}
	report.HistoryRun = record.Run

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		writeError("encode report: " + err.Error())
		return 2
	}
	data = append(data, '\n')

	if opts.reportPath != "" {
		if err := writeFile(opts.reportPath, data); err != nil {
			writeError("write report: " + err.Error())
			return 2
		}
	}
	if _, err := os.Stdout.Write(data); err != nil {
		writeError("write stdout: " + err.Error())
		return 2
	}

	writeSummary(report, opts.historyPath)
	if report.Summary.Failed > 0 {
		return 1
	}
	return 0
}

func parseArgs(args []string) (options, bool, error) {
	opts := options{
		rulesPath:   "testdata/rules/rules.json",
		casesPath:   "testdata/evaluation/cases.json",
		historyPath: "testdata/history/evaluations.jsonl",
		reportPath:  "testdata/history/last-report.json",
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "-help" || arg == "--help":
			return opts, true, nil
		case arg == "-rules" || arg == "-cases" || arg == "-history" || arg == "-report":
			if i+1 >= len(args) {
				return opts, false, argumentError("missing value for " + arg)
			}
			i++
			setOption(&opts, arg, args[i])
		case startsWith(arg, "-rules="):
			opts.rulesPath = arg[len("-rules="):]
		case startsWith(arg, "-cases="):
			opts.casesPath = arg[len("-cases="):]
		case startsWith(arg, "-history="):
			opts.historyPath = arg[len("-history="):]
		case startsWith(arg, "-report="):
			opts.reportPath = arg[len("-report="):]
		default:
			return opts, false, argumentError("unknown argument: " + arg)
		}
	}
	return opts, false, nil
}

func setOption(opts *options, name, value string) {
	switch name {
	case "-rules":
		opts.rulesPath = value
	case "-cases":
		opts.casesPath = value
	case "-history":
		opts.historyPath = value
	case "-report":
		opts.reportPath = value
	}
}

func writeSummary(report evaluation.Report, historyPath string) {
	os.Stderr.WriteString(
		"rule_version=" + report.RuleVersion +
			" case_set_version=" + report.CaseSetVersion +
			" total=" + decimal(report.Summary.Total) +
			" hits=" + decimal(report.Summary.Hits) +
			" missed_redactions=" + decimal(report.Summary.MissedRedactions) +
			" false_redactions=" + decimal(report.Summary.FalseRedactions) +
			" retained=" + decimal(report.Summary.Retained) +
			" history_run=" + decimal(report.HistoryRun) +
			" history=" + historyPath + "\n",
	)
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(parentDir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func parentDir(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			if i == 0 {
				return "/"
			}
			return path[:i]
		}
	}
	return "."
}

func startsWith(value, prefix string) bool {
	if len(value) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if value[i] != prefix[i] {
			return false
		}
	}
	return true
}

func decimal(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 20)
	for value > 0 {
		digits = append(digits, byte('0'+value%10))
		value /= 10
	}
	for left, right := 0, len(digits)-1; left < right; left, right = left+1, right-1 {
		digits[left], digits[right] = digits[right], digits[left]
	}
	return string(digits)
}

func writeError(message string) {
	os.Stderr.WriteString("rules-eval: " + message + "\n")
}

func usage() string {
	return "Usage: rules-eval [-rules path] [-cases path] [-history path] [-report path]\n" +
		"Defaults are relative to the repository root.\n"
}

type argumentError string

func (e argumentError) Error() string {
	return string(e)
}
