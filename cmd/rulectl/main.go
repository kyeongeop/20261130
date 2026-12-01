package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"detection-rules/rules"
)

const defaultConfigPath = "data/rules.json"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "rulectl:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		writeUsage(stderr)
		return errors.New("a command is required")
	}
	switch args[0] {
	case "validate":
		return runValidate(args[1:], stdout)
	case "evaluate", "explain":
		return runEvaluate(args[1:], stdout)
	case "conflicts":
		return runConflicts(args[1:], stdout)
	case "rules":
		return runRules(args[1:], stdout)
	case "help", "-h", "--help":
		writeUsage(stdout)
		return nil
	default:
		writeUsage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func writeUsage(w io.Writer) {
	fmt.Fprintln(w, `usage: rulectl <command> [flags]

commands:
  validate    validate packages, rules, suppressions, and exceptions
  evaluate    resolve events and show the primary rule plus suppressed rules
  conflicts   show only events where two or more rules matched
  rules       list effective rule priorities

common flags:
  -config PATH   rule file (default data/rules.json)
  -pretty        indent JSON output (default true)

evaluate/conflicts flags:
  -events PATH   event file (default data/events.json)
  -event JSON    inline event object; overrides -events
  -at TIME       evaluate exceptions/suppressions at RFC3339 TIME
  -format MODE   json or text (default json)`)
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func loadEngine(path string) (*rules.Engine, error) {
	cfg, err := rules.LoadConfig(path)
	if err != nil {
		return nil, err
	}
	engine, err := rules.NewEngine(*cfg)
	if err != nil {
		return nil, fmt.Errorf("invalid rule config: %w", err)
	}
	return engine, nil
}

func writeJSON(w io.Writer, value any, pretty bool) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	if pretty {
		encoder.SetIndent("", "  ")
	}
	return encoder.Encode(value)
}

func runValidate(args []string, stdout io.Writer) error {
	fs := newFlagSet("validate")
	configPath := fs.String("config", defaultConfigPath, "rule config path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := rules.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	engine, err := rules.NewEngine(*cfg)
	if err != nil {
		return fmt.Errorf("invalid rule config: %w", err)
	}
	fmt.Fprintf(stdout, "ok: %d packages, %d rules, %d effective rules, %d suppressions, %d exceptions\n",
		len(cfg.Packages), len(cfg.Rules), len(engine.EffectiveRules()), engine.SuppressionCount(), len(cfg.Exceptions))
	return nil
}

func runRules(args []string, stdout io.Writer) error {
	fs := newFlagSet("rules")
	configPath := fs.String("config", defaultConfigPath, "rule config path")
	pretty := fs.Bool("pretty", true, "indent JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	engine, err := loadEngine(*configPath)
	if err != nil {
		return err
	}
	return writeJSON(stdout, map[string]any{"rules": engine.EffectiveRules()}, *pretty)
}

type evaluationOutput struct {
	Results []rules.Resolution `json:"results"`
}

type conflictOutput struct {
	Conflicts []rules.Resolution `json:"conflicts"`
	Count     int                `json:"count"`
}

func runEvaluate(args []string, stdout io.Writer) error {
	return runResolution(args, stdout, false)
}

func runConflicts(args []string, stdout io.Writer) error {
	return runResolution(args, stdout, true)
}

func runResolution(args []string, stdout io.Writer, onlyConflicts bool) error {
	fs := newFlagSet("evaluate")
	configPath := fs.String("config", defaultConfigPath, "rule config path")
	eventsPath := fs.String("events", "data/events.json", "event file path")
	eventJSON := fs.String("event", "", "inline event JSON")
	atValue := fs.String("at", "", "evaluation time in RFC3339")
	format := fs.String("format", "json", "json or text")
	pretty := fs.Bool("pretty", true, "indent JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *format != "json" && *format != "text" {
		return fmt.Errorf("unsupported format %q (want json or text)", *format)
	}
	engine, err := loadEngine(*configPath)
	if err != nil {
		return err
	}
	events, err := readEvents(*eventJSON, *eventsPath)
	if err != nil {
		return err
	}
	var at time.Time
	if *atValue != "" {
		at, err = time.Parse(time.RFC3339, *atValue)
		if err != nil {
			return fmt.Errorf("parse -at: %w", err)
		}
	}
	results := make([]rules.Resolution, 0, len(events))
	for _, event := range events {
		var result rules.Resolution
		if at.IsZero() {
			result = engine.Evaluate(event)
		} else {
			result = engine.EvaluateAt(event, at)
		}
		if onlyConflicts && !result.HasConflict {
			continue
		}
		results = append(results, result)
	}
	if *format == "text" {
		writeText(stdout, results)
		return nil
	}
	if onlyConflicts {
		return writeJSON(stdout, conflictOutput{Conflicts: results, Count: len(results)}, *pretty)
	}
	return writeJSON(stdout, evaluationOutput{Results: results}, *pretty)
}

func readEvents(inline, path string) ([]rules.Event, error) {
	if strings.TrimSpace(inline) != "" {
		event, err := rules.DecodeEvent([]byte(inline))
		if err != nil {
			return nil, err
		}
		return []rules.Event{event}, nil
	}
	return rules.LoadEvents(path)
}

func writeText(w io.Writer, results []rules.Resolution) {
	for index, result := range results {
		if index > 0 {
			fmt.Fprintln(w)
		}
		eventID := result.EventID
		if eventID == "" {
			eventID = "(unnamed)"
		}
		fmt.Fprintf(w, "event %s  at=%s  conflict=%t\n", eventID,
			result.EvaluatedAt.Format(time.RFC3339), result.HasConflict)
		if result.PrimaryRule == nil {
			fmt.Fprintln(w, "  primary: none")
		} else {
			primary := result.PrimaryRule
			fmt.Fprintf(w, "  primary: %s  package=%s  priority=%d (%s)\n",
				primary.RuleID, primary.PackageID, primary.Priority, primary.PriorityFrom)
		}
		for _, suppressed := range result.Suppressed {
			fmt.Fprintf(w, "  suppressed: %s  priority=%d  reason=%s",
				suppressed.RuleID, suppressed.Priority, suppressed.Reason)
			if len(suppressed.SuppressedBy) > 0 {
				fmt.Fprintf(w, "  by=%s", strings.Join(suppressed.SuppressedBy, ","))
			}
			fmt.Fprintln(w)
		}
		if result.CycleDetected {
			fmt.Fprintln(w, "  warning: suppression cycle; fallback primary chosen by priority")
		}
	}
}
