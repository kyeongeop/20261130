// Command rotctl is the key-rotation cleanup console: it scans local
// config, env and task-definition files for stale references to retired
// key versions, emits an executable JSON checklist, and applies the
// cleanup without ever auto-reactivating an old key on failure.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"rotctl/internal/checklist"
	"rotctl/internal/executor"
	"rotctl/internal/refs"
	"rotctl/internal/scanner"
	"rotctl/internal/state"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "rotctl:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("missing command")
	}
	switch args[0] {
	case "scan":
		return cmdScan(args[1:])
	case "apply":
		return cmdApply(args[1:])
	case "status":
		return cmdStatus(args[1:])
	case "reactivate":
		return cmdReactivate(args[1:])
	}
	usage()
	return fmt.Errorf("unknown command %q", args[0])
}

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  rotctl scan --root DIR --old-key ID [--old-key ID...] [--old-key-file F]... --new-key ID --out FILE
  rotctl apply --checklist FILE --db FILE
  rotctl status --db FILE
  rotctl reactivate --db FILE --key ID --confirm
`)
}

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint([]string(*m)) }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	root := fs.String("root", ".", "directory to scan")
	newKey := fs.String("new-key", "", "replacement key id")
	out := fs.String("out", "checklist.json", "checklist output path")
	var oldKeys, oldKeyFiles multiFlag
	fs.Var(&oldKeys, "old-key", "retired key id (repeatable)")
	fs.Var(&oldKeyFiles, "old-key-file", "retired key material file; its SHA-256 fingerprint is matched (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	set := refs.New()
	for _, id := range oldKeys {
		if err := set.AddID(id); err != nil {
			return err
		}
	}
	for _, f := range oldKeyFiles {
		if err := set.AddKeyFile(f); err != nil {
			return err
		}
	}
	if len(set.Patterns()) == 0 {
		return errors.New("scan: at least one --old-key or --old-key-file is required")
	}
	if *newKey == "" {
		return errors.New("scan: --new-key is required")
	}
	cl, err := scanner.Scan(*root, set, *newKey)
	if err != nil {
		return err
	}
	if err := checklist.Save(*out, cl); err != nil {
		return err
	}
	fmt.Printf("scanned %s: %d stale reference(s) -> %s\n", *root, len(cl.Items), *out)
	return nil
}

func cmdApply(args []string) error {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	clPath := fs.String("checklist", "checklist.json", "checklist to execute")
	dbPath := fs.String("db", "rotstate.json", "state database path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cl, err := checklist.Load(*clPath)
	if err != nil {
		return err
	}
	store, err := state.Open(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	ex := &executor.Executor{Store: store}
	res, applyErr := ex.Apply(cl)
	if saveErr := checklist.Save(*clPath, cl); saveErr != nil {
		return saveErr
	}
	fmt.Printf("apply: %d done, %d failed, %d drifted, %d skipped\n",
		res.Done, res.Failed, res.Drifted, res.Skipped)
	return applyErr
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	dbPath := fs.String("db", "rotstate.json", "state database path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store, err := state.Open(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	keys, err := store.Keys()
	if err != nil {
		return err
	}
	for id, st := range keys {
		fmt.Printf("key %s: %s\n", id, st)
	}
	summary, err := store.Summary()
	if err != nil {
		return err
	}
	for status, n := range summary {
		fmt.Printf("items %s: %d\n", status, n)
	}
	return nil
}

// cmdReactivate is the explicit, manual escape hatch. It is the only code
// path allowed to move a key back to active, and it requires --confirm.
func cmdReactivate(args []string) error {
	fs := flag.NewFlagSet("reactivate", flag.ContinueOnError)
	dbPath := fs.String("db", "rotstate.json", "state database path")
	key := fs.String("key", "", "key id to reactivate")
	confirm := fs.Bool("confirm", false, "confirm manual reactivation")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *key == "" || !*confirm {
		return errors.New("reactivate: --key and --confirm are both required")
	}
	store, err := state.Open(*dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.TransitionKey(*key, state.StateActive, true); err != nil {
		return err
	}
	fmt.Printf("key %s manually reactivated\n", *key)
	return nil
}
