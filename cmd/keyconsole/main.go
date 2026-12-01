package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"keyrotation/audit"
	"keyrotation/rotation"
)

type paths struct {
	state   string
	audit   string
	master  string
	dataDir string
}

type operationFlags struct {
	subject   string
	reason    string
	requestID string
	keyID     string
	version   int
	name      string
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	command, args := args[0], args[1:]
	switch command {
	case "create":
		return runCreate(ctx, args, stdout, stderr)
	case "metadata":
		return runSimple(ctx, args, stdout, stderr, "metadata", audit.ActionViewMetadata)
	case "rotate":
		return runSimple(ctx, args, stdout, stderr, "rotate", audit.ActionRotate)
	case "pause":
		return runSimple(ctx, args, stdout, stderr, "pause", audit.ActionPause)
	case "rollback":
		return runRollback(ctx, args, stdout, stderr)
	case "destroy":
		return runDestroy(ctx, args, stdout, stderr)
	case "audit":
		return runAudit(args, stdout, stderr)
	case "verify":
		return runVerify(args, stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", command)
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage: keyconsole <command> [flags]

Commands:
  create    create a local key and version 1
  metadata  view key metadata (audited)
  rotate    create and activate a new version (audited)
  pause     pause the key (audited)
  rollback  activate a previous version (audited)
  destroy   destroy the key or one version (audited)
  audit     print the append-only audit log after verifying its hash chain
  verify    verify the audit hash chain without printing records

Every mutating or metadata-view command requires:
  --subject NAME --reason TEXT --request-id ID

Common local flags:
  --data-dir DIR       default .keyconsole
  --state-file PATH    default <data-dir>/keys.json
  --audit-file PATH    default <data-dir>/audit.jsonl
  --master-key PATH    default <data-dir>/master.key`)
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func bindPaths(fs *flag.FlagSet, dataDir, statePath, auditPath, masterPath *string) {
	fs.StringVar(dataDir, "data-dir", ".keyconsole", "local console data directory")
	fs.StringVar(statePath, "state-file", "", "key state fixture path")
	fs.StringVar(auditPath, "audit-file", "", "append-only audit file path")
	fs.StringVar(masterPath, "master-key", "", "AES master key path")
}

func resolvePaths(dataDir, statePath, auditPath, masterPath string) paths {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = ".keyconsole"
	}
	p := paths{dataDir: dir}
	p.state = statePath
	if p.state == "" {
		p.state = filepath.Join(dir, "keys.json")
	}
	p.audit = auditPath
	if p.audit == "" {
		p.audit = filepath.Join(dir, "audit.jsonl")
	}
	p.master = masterPath
	if p.master == "" {
		p.master = filepath.Join(dir, "master.key")
	}
	return p
}

func bindOperation(fs *flag.FlagSet, op *operationFlags) {
	fs.StringVar(&op.subject, "subject", "", "operator identity")
	fs.StringVar(&op.subject, "actor", "", "alias for --subject")
	fs.StringVar(&op.reason, "reason", "", "reason for the operation")
	fs.StringVar(&op.requestID, "request-id", "", "caller request identifier")
	fs.StringVar(&op.keyID, "key", "", "key id")
}

func operationRequest(op operationFlags) audit.Request {
	return audit.Request{
		Subject:   op.subject,
		Reason:    op.reason,
		RequestID: op.requestID,
	}
}

func openService(p paths) (*rotation.Service, *audit.Log, *rotation.SQLStore, error) {
	log, err := audit.Open(p.audit)
	if err != nil {
		return nil, nil, nil, err
	}
	store, err := rotation.OpenSQLStore(p.state)
	if err != nil {
		_ = log.Close()
		return nil, nil, nil, err
	}
	master, err := rotation.LoadOrCreateMasterKey(p.master)
	if err != nil {
		_ = store.Close()
		_ = log.Close()
		return nil, nil, nil, err
	}
	sealer, err := rotation.NewSealer(master)
	if err != nil {
		_ = store.Close()
		_ = log.Close()
		return nil, nil, nil, err
	}
	return rotation.NewService(store, log, sealer), log, store, nil
}

func runCreate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("create", stderr)
	var p paths
	var op operationFlags
	bindPaths(fs, &p.dataDir, &p.state, &p.audit, &p.master)
	bindOperation(fs, &op)
	fs.StringVar(&op.name, "name", "", "human-readable key name")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	op.version = 0
	if op.keyID == "" {
		fmt.Fprintln(stderr, "--key is required")
		return 2
	}
	service, log, store, err := openService(resolvePaths(p.dataDir, p.state, p.audit, p.master))
	if err != nil {
		return writeError(stderr, err)
	}
	defer log.Close()
	defer store.Close()
	meta, err := service.CreateKey(ctx, operationRequest(op), rotation.CreateSpec{
		ID: op.keyID, Name: op.name,
	})
	if err != nil {
		return writeError(stderr, err)
	}
	return writeJSON(stdout, meta)
}

func runSimple(ctx context.Context, args []string, stdout, stderr io.Writer, command, action string) int {
	fs := newFlagSet(command, stderr)
	var p paths
	var op operationFlags
	bindPaths(fs, &p.dataDir, &p.state, &p.audit, &p.master)
	bindOperation(fs, &op)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := requireKeyAndRequest(op); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	service, log, store, err := openService(resolvePaths(p.dataDir, p.state, p.audit, p.master))
	if err != nil {
		return writeError(stderr, err)
	}
	defer log.Close()
	defer store.Close()
	req := operationRequest(op)
	var result any
	switch action {
	case audit.ActionViewMetadata:
		result, err = service.ViewMetadata(ctx, req, op.keyID)
	case audit.ActionRotate:
		result, err = service.Rotate(ctx, req, op.keyID)
	case audit.ActionPause:
		result, err = service.Pause(ctx, req, op.keyID)
	default:
		err = errors.New("unsupported command")
	}
	if err != nil {
		return writeError(stderr, err)
	}
	return writeJSON(stdout, result)
}

func runRollback(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("rollback", stderr)
	var p paths
	var op operationFlags
	bindPaths(fs, &p.dataDir, &p.state, &p.audit, &p.master)
	bindOperation(fs, &op)
	fs.IntVar(&op.version, "version", 0, "version to activate")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := requireKeyAndRequest(op); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if op.version < 1 {
		fmt.Fprintln(stderr, "--version must be at least 1")
		return 2
	}
	return withService(ctx, p, stdout, stderr, func(service *rotation.Service) (any, error) {
		return service.Rollback(ctx, operationRequest(op), op.keyID, op.version)
	})
}

func runDestroy(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("destroy", stderr)
	var p paths
	var op operationFlags
	bindPaths(fs, &p.dataDir, &p.state, &p.audit, &p.master)
	bindOperation(fs, &op)
	fs.IntVar(&op.version, "version", 0, "destroy one version; 0 destroys the key")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := requireKeyAndRequest(op); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if op.version < 0 {
		fmt.Fprintln(stderr, "--version cannot be negative")
		return 2
	}
	return withService(ctx, p, stdout, stderr, func(service *rotation.Service) (any, error) {
		return service.Destroy(ctx, operationRequest(op), op.keyID, op.version)
	})
}

func withService(ctx context.Context, p paths, stdout, stderr io.Writer, fn func(*rotation.Service) (any, error)) int {
	service, log, store, err := openService(resolvePaths(p.dataDir, p.state, p.audit, p.master))
	if err != nil {
		return writeError(stderr, err)
	}
	defer log.Close()
	defer store.Close()
	result, err := fn(service)
	if err != nil {
		return writeError(stderr, err)
	}
	return writeJSON(stdout, result)
}

func runAudit(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("audit", stderr)
	var p paths
	bindPaths(fs, &p.dataDir, &p.state, &p.audit, &p.master)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	resolved := resolvePaths(p.dataDir, p.state, p.audit, p.master)
	entries, err := audit.ReadAll(resolved.audit)
	if err != nil {
		return writeError(stderr, err)
	}
	return writeJSON(stdout, entries)
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("verify", stderr)
	var p paths
	bindPaths(fs, &p.dataDir, &p.state, &p.audit, &p.master)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	resolved := resolvePaths(p.dataDir, p.state, p.audit, p.master)
	entries, err := audit.ReadAll(resolved.audit)
	if err != nil {
		return writeError(stderr, err)
	}
	fmt.Fprintf(stdout, "verified %d audit records\n", len(entries))
	return 0
}

func requireKeyAndRequest(op operationFlags) error {
	if strings.TrimSpace(op.keyID) == "" {
		return errors.New("--key is required")
	}
	if err := audit.ValidateRequest(operationRequest(op)); err != nil {
		return errors.New("--subject, --reason, and --request-id are required")
	}
	return nil
}

func writeJSON(w io.Writer, value any) int {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return 1
	}
	return 0
}

func writeError(w io.Writer, err error) int {
	fmt.Fprintf(w, "error: %v\n", err)
	return 1
}
