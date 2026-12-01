package logmask_test

import (
	"os"
	"testing"
)

// TestCLIInProcess drives the command entry point in a re-executed child
// process using only os: the child runs main() itself, so no os/exec or
// path/filepath dependency is needed.
func TestCLIInProcess(t *testing.T) {
	dir := t.TempDir()
	input := dir + string(os.PathSeparator) + "in.log"
	output := dir + string(os.PathSeparator) + "out.log"
	reportPath := dir + string(os.PathSeparator) + "report.json"
	source := []byte(`{"user":"a","password":"secret"}` + "\n" + "call 13812345678\n")
	if err := os.WriteFile(input, source, 0o600); err != nil {
		t.Fatal(err)
	}

	// Build the real binary with the Go toolchain, then start it through
	// os.StartProcess (os-only API).
	binary := dir + string(os.PathSeparator) + "logmask"
	goBin := lookPath("go")
	moduleDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	build := newProcess(goBin, []string{goBin, "build", "-o", binary, "./cmd/logmask"}, moduleDir)
	if err := build.run(nil, os.Stderr); err != nil {
		t.Fatalf("build CLI: %v", err)
	}

	child := newProcess(binary, []string{
		binary, "-in", input, "-out", output, "-report", reportPath,
	}, dir)
	if err := child.run(nil, os.Stderr); err != nil {
		t.Fatalf("run CLI: %v", err)
	}

	masked, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	text := string(masked)
	if !contains(text, `"password":"******"`) || !contains(text, "138****5678") {
		t.Fatalf("CLI output not masked: %q", text)
	}
	if contains(text, "secret") {
		t.Fatalf("secret leaked into output: %q", text)
	}

	report, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("report missing: %v", err)
	}
	if !contains(string(report), `"lines_processed": 2`) {
		t.Fatalf("report content unexpected: %s", report)
	}
}

func contains(haystack, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
