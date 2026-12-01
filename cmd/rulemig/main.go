package main

import (
	"flag"
	"fmt"
	"os"

	"example.com/detection-rule-orchestration/migrate"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "rulemig:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("rulemig", flag.ContinueOnError)
	input := flags.String("in", "", "path to the legacy rule JSON file")
	reportPath := flags.String("report", "", "path for the migration report JSON")
	rulesPath := flags.String("out", "", "path for the migrated platform rules JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}

	if *input == "" {
		return fmt.Errorf("missing required -in flag")
	}

	report, err := migrate.MigrateFile(*input)
	if err != nil {
		return err
	}

	if *reportPath != "" {
		if err := migrate.WriteReport(*reportPath, report); err != nil {
			return err
		}
	}
	if *rulesPath != "" {
		if err := migrate.WriteRules(*rulesPath, report.Migrated); err != nil {
			return err
		}
	}

	if *reportPath == "" && *rulesPath == "" {
		data, err := migrate.EncodeReport(report)
		if err != nil {
			return err
		}
		if _, err := os.Stdout.Write(data); err != nil {
			return err
		}
	}

	fmt.Fprintf(os.Stderr, "rulemig: total=%d migrated=%d manual=%d\n",
		report.Summary.Total, report.Summary.Migrated, report.Summary.Manual)
	return nil
}
