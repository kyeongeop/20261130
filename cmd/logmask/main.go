package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"logmasking/internal/policy"
	"logmasking/internal/service"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	if err := dispatch(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "logmask:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: logmask <process|overview> [flags]")
}

func dispatch(command string, args []string) error {
	switch command {
	case "process":
		return runProcess(args)
	case "overview":
		return runOverview(args)
	default:
		usage()
		return fmt.Errorf("unknown command %q", command)
	}
}

func runProcess(args []string) error {
	flags := flag.NewFlagSet("process", flag.ContinueOnError)
	policiesPath := flags.String("policies", "", "path to tenant policies JSON")
	tenantID := flags.String("tenant", "", "tenant the task is bound to")
	inputPath := flags.String("input", "", "JSONL input file")
	outputPath := flags.String("output", "", "masked JSONL output file")
	exportAs := flags.String("export-as", "", "tenant identity requesting the export")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *policiesPath == "" || *tenantID == "" || *inputPath == "" || *outputPath == "" {
		return fmt.Errorf("policies, tenant, input and output are required")
	}

	requester := *exportAs
	if requester == "" {
		requester = *tenantID
	}

	store, err := policy.Load(*policiesPath)
	if err != nil {
		return err
	}
	app := service.New(store)

	bound, err := app.CreateTask("cli-task", *tenantID)
	if err != nil {
		return err
	}

	input, err := os.Open(*inputPath)
	if err != nil {
		return err
	}
	defer input.Close()

	if _, err = app.Ingest(bound.ID(), input); err != nil {
		return err
	}

	output, err := os.Create(*outputPath)
	if err != nil {
		return err
	}
	defer output.Close()

	if err := app.Export(requester, bound.ID(), output); err != nil {
		return err
	}

	return writeJSON(os.Stdout, map[string]any{
		"task_id":     bound.ID(),
		"tenant_id":   bound.TenantID(),
		"masked":      bound.MaskedCount(),
		"exported_as": requester,
		"output":      *outputPath,
	})
}

func runOverview(args []string) error {
	flags := flag.NewFlagSet("overview", flag.ContinueOnError)
	policiesPath := flags.String("policies", "", "path to tenant policies JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *policiesPath == "" {
		return fmt.Errorf("policies is required")
	}

	store, err := policy.Load(*policiesPath)
	if err != nil {
		return err
	}
	app := service.New(store)
	return writeJSON(os.Stdout, app.AdminOverview())
}

func writeJSON(writer io.Writer, value any) error {
	buffered := bufio.NewWriter(writer)
	encoder := json.NewEncoder(buffered)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return err
	}
	return buffered.Flush()
}
