package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"keyrotation/internal/jsonstore"
	"keyrotation/internal/rotation"
)

// app bundles the console dependencies built from CLI flags.
type app struct {
	console *rotation.Console
	keys    rotation.KeyStore
	out     io.Writer
}

// sink writes audit events to stderr as JSON lines.
type sink struct{ w io.Writer }

func (s sink) Record(_ context.Context, ev rotation.Event) {
	enc := json.NewEncoder(s.w)
	_ = enc.Encode(ev)
}

func newApp(dbPath string, out, audit io.Writer) (*app, error) {
	db, err := sql.Open(jsonstore.DriverName, dbPath)
	if err != nil {
		return nil, err
	}
	// A single connection keeps the JSON file's transaction semantics simple.
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	store, err := rotation.NewStore(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("init store: %w", err)
	}
	keyPath := dbPath + ".keys"
	keys, err := newFileKeyStore(keyPath)
	if err != nil {
		return nil, err
	}
	if err := keys.seed(ctx); err != nil {
		return nil, err
	}
	registry := demoRegistry(keys)
	console := rotation.NewConsole(store, keys, registry, sink{w: audit})
	return &app{console: console, keys: keys, out: out}, nil
}

// demoRegistry builds the three known services, each enforcing that reads
// only succeed against open, non-destroyed key versions.
func demoRegistry(keys rotation.KeyStore) *rotation.StaticRegistry {
	readPolicy := func(version int) bool {
		v, err := keys.Get(context.Background(), version)
		if err != nil {
			return false
		}
		return v.ReadOpen && !v.Destroyed
	}
	return rotation.NewStaticRegistry(
		rotation.NewFakeProbe("auth-service", readPolicy),
		rotation.NewFakeProbe("billing-service", readPolicy),
		rotation.NewFakeProbe("inventory-service", readPolicy),
	)
}

func run(args []string, out, errOut io.Writer) int {
	if len(args) < 1 {
		usage(errOut)
		return 2
	}
	// Split the global flags from the subcommand so "-db" may be placed on
	// either side of the verb, matching typical console usage.
	dbPath := "rotation.json"
	var rest []string
	for i := 0; i < len(args); {
		switch {
		case args[i] == "-db" || args[i] == "--db":
			if i+1 >= len(args) {
				fmt.Fprintln(errOut, "-db requires a path")
				return 2
			}
			dbPath = args[i+1]
			i += 2
		case strings.HasPrefix(args[i], "-db="):
			dbPath = strings.TrimPrefix(args[i], "-db=")
			i++
		case strings.HasPrefix(args[i], "--db="):
			dbPath = strings.TrimPrefix(args[i], "--db=")
			i++
		default:
			rest = append(rest, args[i])
			i++
		}
	}
	if len(rest) == 0 {
		usage(errOut)
		return 2
	}
	a, err := newApp(dbPath, out, errOut)
	if err != nil {
		fmt.Fprintf(errOut, "init failed: %v\n", err)
		return 1
	}
	ctx := context.Background()
	var code int
	switch rest[0] {
	case "start":
		code = a.cmdStart(ctx)
	case "advance":
		code = a.cmdAdvance(ctx, rest[1:])
	case "rollback":
		code = a.cmdRollback(ctx, rest[1:])
	case "status":
		code = a.cmdStatus(ctx, rest[1:])
	case "journal":
		code = a.cmdJournal(ctx, rest[1:])
	case "recovery":
		code = a.cmdRecovery(ctx, rest[1:])
	default:
		usage(errOut)
		code = 2
	}
	return code
}

func usage(w io.Writer) {
	fmt.Fprintln(w, `keyrotation - staged key rotation console with rollback

usage:
  keyrotation [-db PATH] start
  keyrotation [-db PATH] advance <rotation-id>
  keyrotation [-db PATH] rollback <rotation-id>
  keyrotation [-db PATH] status <rotation-id>
  keyrotation [-db PATH] journal <rotation-id>
  keyrotation [-db PATH] recovery <rotation-id> [resolve <note>]`)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
