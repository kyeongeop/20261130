package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"detectionrules"
)

const usageText = `sampleshare - detection-rule sample desensitization

Usage:
  sampleshare export -policy policy.json -input samples.json -output shared.json [-report report.json]
  sampleshare export policy.json samples.json shared.json [report.json]
  sampleshare check -policy policy.json -input samples.json

Exit codes:
  0  all samples passed rule verification
  1  configuration or I/O error
  2  sanitized samples changed rule semantics (report is still written)
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usageText)
		return 1
	}
	switch args[0] {
	case "export":
		return runExport(args[1:])
	case "check":
		return runCheck(args[1:])
	case "help", "-h", "--help":
		fmt.Print(usageText)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usageText)
		return 1
	}
}

func exportFlags() (*flag.FlagSet, *desensitize.FileOptions) {
	options := &desensitize.FileOptions{}
	flags := flag.NewFlagSet("export", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.StringVar(&options.PolicyPath, "policy", "", "desensitization policy JSON file")
	flags.StringVar(&options.InputPath, "input", "", "sample bundle JSON file")
	flags.StringVar(&options.RulesPath, "rules", "", "optional rule bundle JSON file")
	flags.StringVar(&options.OutputPath, "output", "", "sanitized sample bundle to write")
	flags.StringVar(&options.ReportPath, "report", "", "report path (default: <output>.report.json)")
	return flags, options
}

func runExport(args []string) int {
	flags, options := exportFlags()
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	positional := flags.Args()
	if options.InputPath == "" {
		if options.PolicyPath == "" && len(positional) >= 2 {
			options.PolicyPath = positional[0]
			options.InputPath = positional[1]
			if len(positional) >= 3 {
				options.OutputPath = positional[2]
			}
			if len(positional) >= 4 {
				options.ReportPath = positional[3]
			}
		} else if options.PolicyPath != "" && len(positional) >= 2 {
			options.InputPath = positional[0]
			options.OutputPath = positional[1]
			if len(positional) >= 3 {
				options.ReportPath = positional[2]
			}
		}
	}
	if options.InputPath == "" || options.OutputPath == "" {
		fmt.Fprint(os.Stderr, usageText)
		return 1
	}
	result, err := desensitize.ExportFiles(*options)
	if result != nil && result.Report != nil {
		printSummary(os.Stdout, result.Report)
	}
	if err != nil {
		if errors.Is(err, desensitize.ErrSemanticChanged) {
			fmt.Fprintf(os.Stderr, "语义已变化：脱敏后的样本未通过规则测试，请检查脱敏报告并调整策略。\n%v\n", err)
			return 2
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runCheck(args []string) int {
	options := &desensitize.FileOptions{}
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.StringVar(&options.PolicyPath, "policy", "", "desensitization policy JSON file")
	flags.StringVar(&options.InputPath, "input", "", "sample bundle JSON file")
	flags.StringVar(&options.RulesPath, "rules", "", "optional rule bundle JSON file")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	bundle, err := desensitize.LoadBundle(options.InputPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	policy := desensitize.Policy{Version: desensitize.Version}
	if bundle.Policy != nil {
		policy = *bundle.Policy
	}
	if options.PolicyPath != "" {
		policy, err = desensitize.LoadPolicy(options.PolicyPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	rules := bundle.Rules
	if options.RulesPath != "" {
		rules, err = desensitize.LoadRules(options.RulesPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	result, exportErr := desensitize.Export(policy, bundle.Samples, rules)
	if result == nil {
		fmt.Fprintln(os.Stderr, exportErr)
		return 1
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(result.Report)
	if exportErr != nil {
		if errors.Is(exportErr, desensitize.ErrSemanticChanged) {
			fmt.Fprintln(os.Stderr, "语义已变化：脱敏后的样本未通过规则测试。")
			return 2
		}
		fmt.Fprintln(os.Stderr, exportErr)
		return 1
	}
	return 0
}

func printSummary(out *os.File, report *desensitize.Report) {
	fmt.Fprintf(out, "status=%s samples=%d passed=%d failed=%d replacements=%d masked=%d exceptions=%d semantic_changes=%d\n",
		report.Status,
		report.Summary.Samples,
		report.Summary.Passed,
		report.Summary.Failed,
		report.Summary.FieldReplacements,
		report.Summary.TokensMasked,
		report.Summary.ExceptionsApplied,
		report.Summary.SemanticChanges,
	)
}
