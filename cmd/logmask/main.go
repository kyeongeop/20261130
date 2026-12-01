package main

import (
	"encoding/json"
	"os"

	"logmask"
)

const usage = `logmask - streaming log desensitization with large-file protection

Usage:
  logmask -in INPUT -out OUTPUT [-config CONFIG.json] [-report REPORT.json]

Limits (overridable via config JSON, zero means built-in default):
  chunk_size        read buffer size, default 64 KiB
  max_line_bytes    lines longer than this are skipped and recorded
  max_total_bytes   total throughput budget; the remainder is skipped
  mask_json         mask sensitive JSON object keys (password, token, ...)
  mask_text         mask emails, mobile and ID/bank-card numbers in text

Output is written to a temporary file and renamed only on success, so a
failed run never leaves a same-named result that looks complete.
`

type cliArgs struct {
	input  string
	output string
	config string
	report string
}

func main() {
	args, err := parseArgs(os.Args[1:])
	if err != nil || args.input == "" || args.output == "" {
		os.Stderr.WriteString(usage)
		if err != nil {
			os.Stderr.WriteString("error: " + err.Error() + "\n")
		}
		os.Exit(2)
	}

	cfg := logmask.Config{MaskJSON: true, MaskText: true}
	if args.config != "" {
		cfg, err = logmask.LoadConfig(args.config)
		if err != nil {
			fail(err)
		}
	}
	if args.report != "" {
		cfg.ReportPath = args.report
	}

	report, err := logmask.ProcessFile(args.input, args.output, cfg)
	if err != nil {
		fail(err)
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail(err)
	}
	os.Stdout.Write(append(encoded, '\n'))
}

func parseArgs(argv []string) (cliArgs, error) {
	var args cliArgs
	for i := 0; i < len(argv); i++ {
		token := argv[i]
		if token == "-h" || token == "--help" {
			os.Stdout.WriteString(usage)
			os.Exit(0)
		}
		if len(token) < 2 || token[0] != '-' {
			return args, &usageError{token: token}
		}
		if i+1 >= len(argv) {
			return args, &usageError{token: token}
		}
		value := argv[i+1]
		i++
		switch token {
		case "-in", "--in", "-input":
			args.input = value
		case "-out", "--out", "-output":
			args.output = value
		case "-config", "--config":
			args.config = value
		case "-report", "--report":
			args.report = value
		default:
			return args, &usageError{token: token}
		}
	}
	return args, nil
}

type usageError struct{ token string }

func (e *usageError) Error() string { return "unknown or malformed argument: " + e.token }

func fail(err error) {
	os.Stderr.WriteString("logmask: " + err.Error() + "\n")
	os.Exit(1)
}
