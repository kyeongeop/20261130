package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"ruleplatform/offline"
)

func main() {
	code, err := run(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}

func run(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		printUsage(stderr)
		return 2, errors.New("subcommand is required")
	}
	switch args[0] {
	case "create":
		return runCreate(args[1:], stdout, stderr)
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "install":
		return runInstall(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0, nil
	default:
		printUsage(stderr)
		return 2, fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func runCreate(args []string, stdout, stderr io.Writer) (int, error) {
	flags := flag.NewFlagSet("create", flag.ContinueOnError)
	flags.SetOutput(stderr)
	input := flags.String("input", "", "producer manifest JSON")
	output := flags.String("out", "", "output package directory")
	if err := flags.Parse(args); err != nil {
		return 2, err
	}
	if *input == "" || *output == "" {
		return 2, errors.New("create requires -input and -out")
	}
	m, report, err := offline.CreatePackage(*input, *output, time.Now())
	if err != nil {
		printReport(stderr, m, report)
		return 1, err
	}
	fmt.Fprintf(stdout, "created package %s at %s\nmode: %s\n", m.PackageID, *output, report.Mode)
	if report.TrialOnly {
		fmt.Fprintln(stdout, "warning: missing versions; this package can only be installed for trial run")
	}
	return 0, nil
}

func runValidate(args []string, stdout, stderr io.Writer) (int, error) {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	packagePath := flags.String("package", "", "package directory or manifest file")
	engineVersion := flags.String("engine-version", os.Getenv("RULE_ENGINE_VERSION"), "installed engine version")
	asJSON := flags.Bool("json", false, "emit JSON report")
	if err := flags.Parse(args); err != nil {
		return 2, err
	}
	if *packagePath == "" {
		return 2, errors.New("validate requires -package")
	}
	report, err := offline.ValidatePackage(*packagePath, *engineVersion)
	if err != nil {
		return 2, err
	}
	if *asJSON {
		if err := writeJSON(stdout, report); err != nil {
			return 1, err
		}
	} else {
		printReport(stdout, nil, report)
	}
	if !report.Valid {
		return 2, offline.ErrInvalidPackage
	}
	return 0, nil
}

func runInstall(args []string, stdout, stderr io.Writer) (int, error) {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(stderr)
	packagePath := flags.String("package", "", "package directory or manifest file")
	stateDir := flags.String("state", "", "receiver state directory")
	engineVersion := flags.String("engine-version", os.Getenv("RULE_ENGINE_VERSION"), "installed engine version")
	forceTrial := flags.Bool("trial", false, "force a trial deployment without touching current rules")
	asJSON := flags.Bool("json", false, "emit JSON result")
	if err := flags.Parse(args); err != nil {
		return 2, err
	}
	if *packagePath == "" || *stateDir == "" {
		return 2, errors.New("install requires -package and -state")
	}
	result, err := offline.InstallPackage(*packagePath, offline.InstallOptions{
		StateDir:               *stateDir,
		InstalledEngineVersion: *engineVersion,
		ForceTrial:             *forceTrial,
	})
	if err != nil {
		printReport(stderr, nil, result.Report)
		return 1, err
	}
	if *asJSON {
		if err := writeJSON(stdout, result); err != nil {
			return 1, err
		}
	} else {
		fmt.Fprintf(stdout, "deployed package as %s in %s\n", result.Mode, result.TargetDir)
		if result.Trial {
			fmt.Fprintf(stdout, "trial only: %s\ncurrent rules were not modified\n", result.Reason)
		}
	}
	return 0, nil
}

func printReport(w io.Writer, m *offline.Manifest, report offline.ValidationReport) {
	if m != nil {
		fmt.Fprintf(w, "package: %s\n", m.PackageID)
	}
	fmt.Fprintf(w, "valid: %t\ninstallable: %t\ntrial_only: %t\nmode: %s\n",
		report.Valid, report.Installable, report.TrialOnly, report.Mode)
	for _, check := range report.Checks {
		fmt.Fprintf(w, "  %-9s %s: %s\n", check.Status, check.ID, check.Message)
	}
	for _, issue := range report.Errors {
		fmt.Fprintf(w, "error [%s] %s: %s\n", issue.Code, issue.Field, issue.Message)
	}
	for _, issue := range report.Warnings {
		fmt.Fprintf(w, "warning [%s] %s: %s\n", issue.Code, issue.Field, issue.Message)
	}
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `offline deployment package tool

Usage:
  offpkg create  -input manifest.json -out package-dir
  offpkg validate -package package-dir [-engine-version 2.1.0] [-json]
  offpkg install -package package-dir -state state-dir [-engine-version 2.1.0] [-trial] [-json]

RULE_ENGINE_VERSION can provide the installed engine version. Missing
dependency or engine versions never trigger installation over current rules;
the receiver deploys to trials/<package-id> instead.
`)
}
