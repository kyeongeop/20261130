package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"keyrotation/rotation"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("rotationctl", flag.ContinueOnError)
	flags.SetOutput(stderr)
	inputPath := flags.String("input", "-", "rehearsal request JSON path; use - for stdin")
	pretty := flags.Bool("pretty", true, "indent JSON output")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	input, closeInput, err := openInput(*inputPath, stdin)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if closeInput != nil {
		defer closeInput()
	}

	var request rotation.RehearsalRequest
	decoder := json.NewDecoder(input)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		fmt.Fprintf(stderr, "decode rehearsal request: %v\n", err)
		return 2
	}
	if err := ensureEOF(decoder); err != nil {
		fmt.Fprintf(stderr, "decode rehearsal request: %v\n", err)
		return 2
	}

	runner := rotation.NewRunner(rotation.NewMemoryStore())
	report := runner.Rehearse(context.Background(), request)
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if *pretty {
		encoder.SetIndent("", "  ")
	}
	if err := encoder.Encode(report); err != nil {
		fmt.Fprintf(stderr, "write rehearsal report: %v\n", err)
		return 2
	}
	if report.Status != rotation.StatusPassed {
		return 1
	}
	return 0
}

func openInput(path string, stdin io.Reader) (io.Reader, func() error, error) {
	if path == "" || path == "-" {
		return stdin, nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open rehearsal request: %w", err)
	}
	return file, file.Close, nil
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("multiple JSON values are not allowed")
	}
	return err
}
