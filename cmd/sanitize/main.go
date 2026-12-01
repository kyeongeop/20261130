// Command sanitize runs log desensitization jobs and writes audit records.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"logsanitizer/internal/audit"
	"logsanitizer/internal/service"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = runCmd(os.Args[2:])
	case "verify":
		err = verifyCmd(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		err = fmt.Errorf("unknown subcommand %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sanitize:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: sanitize run -rules FILE -input FILE -output FILE -audit-dir DIR [-operator USER]")
	fmt.Fprintln(os.Stderr, "       sanitize verify -audit-dir DIR")
}

func runCmd(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	rulesPath := fs.String("rules", "", "path to the rule set JSON file")
	inputPath := fs.String("input", "", "path to the raw log file")
	outputPath := fs.String("output", "", "path for the sanitized output file")
	auditDir := fs.String("audit-dir", "", "directory holding the append-only audit log")
	operator := fs.String("operator", defaultOperator(), "person or service account running the job")
	if err := fs.Parse(args); err != nil {
		return err
	}
	missing := make([]string, 0, 4)
	for name, value := range map[string]string{
		"rules": *rulesPath, "input": *inputPath,
		"output": *outputPath, "audit-dir": *auditDir,
	} {
		if value == "" {
			missing = append(missing, "-"+name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required flag(s): %s", strings.Join(missing, ", "))
	}

	jobID, err := newJobID()
	if err != nil {
		return err
	}
	record, err := service.Run(service.Options{
		RulePath:   *rulesPath,
		InputPath:  *inputPath,
		OutputPath: *outputPath,
		AuditDir:   *auditDir,
		Operator:   *operator,
		JobID:      jobID,
	})
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(encoded))
	return nil
}

func verifyCmd(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	auditDir := fs.String("audit-dir", "", "directory holding the append-only audit log")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *auditDir == "" {
		return fmt.Errorf("missing required flag: -audit-dir")
	}
	if err := audit.Verify(*auditDir); err != nil {
		return err
	}
	fmt.Println("audit log verified: hash chain intact and permissions protected")
	return nil
}

func defaultOperator() string {
	for _, key := range []string{"SUDO_USER", "LOGNAME", "USER"} {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return "unknown"
}

func newJobID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "job-" + hex.EncodeToString(raw[:]), nil
}
