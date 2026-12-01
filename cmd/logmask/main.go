package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"logmask"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "logmask:", err)
		}
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("logmask", flag.ContinueOnError)
	flags.SetOutput(stderr)
	batchPath := flags.String("batch", "", "import a historical log file instead of reading stdin")
	outputPath := flags.String("output", "", "write output to this file instead of stdout")
	badPath := flags.String("bad", "", "write rejected records as JSON Lines to this file")
	quiet := flags.Bool("quiet", false, "suppress the final summary")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: logmask [-batch FILE] [-output FILE] [-bad FILE] [-quiet]")
		fmt.Fprintln(stderr, "Without -batch, newline-delimited logs are read from stdin.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if *batchPath != "" && sameFileArg(*badPath, *batchPath) {
		return errors.New("-bad must not refer to the batch input file")
	}
	if sameFileArg(*badPath, *outputPath) {
		return errors.New("-bad and -output must refer to different files")
	}

	masker := logmask.NewDefaultMasker()
	badWriter, closeBad, err := openWriter(*badPath, stderr)
	if err != nil {
		return fmt.Errorf("open bad-record output: %w", err)
	}
	defer closeBad()
	encoder := json.NewEncoder(badWriter)

	var reportErr error
	reportBad := func(bad logmask.BadLine) {
		if reportErr == nil {
			reportErr = encoder.Encode(bad)
		}
	}

	var stats logmask.Stats
	if *batchPath == "" {
		output, closeOutput, err := openWriter(*outputPath, stdout)
		if err != nil {
			return fmt.Errorf("open output: %w", err)
		}
		result, processErr := logmask.ProcessStream(stdin, output, masker, reportBad)
		closeErr := closeOutput()
		stats = result.Stats
		if processErr != nil {
			return processErr
		}
		if closeErr != nil {
			return fmt.Errorf("close output: %w", closeErr)
		}
	} else {
		result, err := runBatch(*batchPath, *outputPath, stdout, masker)
		stats = result.Stats
		for _, bad := range result.BadLines {
			reportBad(bad)
		}
		if err != nil {
			return err
		}
	}
	if reportErr != nil {
		return fmt.Errorf("write bad-record output: %w", reportErr)
	}
	if !*quiet {
		mode := "stream"
		if *batchPath != "" {
			mode = "batch"
		}
		fmt.Fprintf(stderr,
			"logmask: %s: %d lines, %d processed, %d failed, %d skipped\n",
			mode, stats.Lines, stats.Processed, stats.Failed, stats.Skipped)
	}
	return nil
}

func runBatch(inputPath, outputPath string, stdout io.Writer, masker *logmask.Masker) (logmask.BatchResult, error) {
	if outputPath == "" || outputPath == "-" {
		input, err := os.Open(inputPath)
		if err != nil {
			return logmask.BatchResult{}, fmt.Errorf("open input: %w", err)
		}
		defer input.Close()
		return logmask.ProcessBatch(input, stdout, masker)
	}
	return logmask.ProcessBatchFiles(inputPath, outputPath, masker)
}

func openWriter(path string, fallback io.Writer) (io.Writer, func() error, error) {
	if path == "" || path == "-" {
		return fallback, func() error { return nil }, nil
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	return file, file.Close, nil
}

func sameFileArg(left, right string) bool {
	if left == "" || right == "" || left == "-" || right == "-" {
		return false
	}
	leftPath, leftErr := filepath.Abs(left)
	rightPath, rightErr := filepath.Abs(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	if filepath.Clean(leftPath) == filepath.Clean(rightPath) {
		return true
	}
	leftInfo, leftErr := os.Stat(leftPath)
	rightInfo, rightErr := os.Stat(rightPath)
	if leftErr == nil && rightErr == nil {
		return os.SameFile(leftInfo, rightInfo)
	}
	return false
}
