package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"ruleplatform/compiler"
	"ruleplatform/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]
	args := os.Args[2:]
	var err error
	switch command {
	case "compile":
		err = runCompile(args)
	case "save":
		err = runSave(args)
	case "status":
		err = runStatus(args)
	case "-h", "--help", "help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "rulec:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: rulec <compile|save|status> [flags]")
}

func ruleFlags(set *flag.FlagSet) (*string, *string, *string) {
	rulePath := set.String("rule", "fixtures/rules/payment_rule.rule", "path to rule source")
	schemaDir := set.String("schemas", "fixtures/schemas", "directory containing JSON schemas")
	storeDir := set.String("store", "data/rules", "storage directory for drafts and artifacts")
	return rulePath, schemaDir, storeDir
}

func runCompile(args []string) error {
	set := flag.NewFlagSet("compile", flag.ExitOnError)
	rulePath, schemaDir, _ := ruleFlags(set)
	jsonOutput := set.Bool("json", false, "emit diagnostics as JSON")
	if err := set.Parse(args); err != nil {
		return err
	}
	source, err := os.ReadFile(*rulePath)
	if err != nil {
		return err
	}
	schemas, err := compiler.LoadSchemas(*schemaDir)
	if err != nil {
		return err
	}
	result := compiler.Compile(string(source), compiler.ChooseSchema(string(source), schemas))
	return printResult(result, *jsonOutput)
}

func runSave(args []string) error {
	set := flag.NewFlagSet("save", flag.ExitOnError)
	rulePath, schemaDir, storeDir := ruleFlags(set)
	jsonOutput := set.Bool("json", false, "emit diagnostics as JSON")
	if err := set.Parse(args); err != nil {
		return err
	}
	source, err := os.ReadFile(*rulePath)
	if err != nil {
		return err
	}
	schemas, err := compiler.LoadSchemas(*schemaDir)
	if err != nil {
		return err
	}
	storage := store.New(*storeDir)
	result, err := compiler.Save(string(source), schemas, storage)
	if err != nil {
		return err
	}
	return printResult(result, *jsonOutput)
}

func runStatus(args []string) error {
	set := flag.NewFlagSet("status", flag.ExitOnError)
	_, _, storeDir := ruleFlags(set)
	if err := set.Parse(args); err != nil {
		return err
	}
	storage := store.New(*storeDir)
	meta, err := storage.LoadMeta()
	if err != nil {
		return err
	}
	payload, _ := json.MarshalIndent(meta, "", "  ")
	fmt.Println(string(payload))
	return nil
}

func printResult(result *compiler.Result, asJSON bool) error {
	if asJSON {
		payload, err := json.MarshalIndent(result.Diagnostics, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(payload))
	} else {
		for _, diag := range result.Diagnostics {
			fmt.Printf("%s %d:%d %s (%s)\n", diag.Severity, diag.Line, diag.Col,
				diag.Message, diag.Code)
		}
	}
	if result.Successful() {
		if !asJSON {
			fmt.Println("compilation ok")
		}
		return nil
	}
	os.Exit(1)
	return nil
}
