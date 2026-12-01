// Command keyrotator runs the key rotation console with a key inventory page.
// Only the Go standard library (crypto, encoding/json, database/sql and the
// net/http stack) is used, backed by local fixture configuration files.
package main

import (
	"flag"
	"log"
	"net/http"

	"keyrotator/internal/importer"
	"keyrotator/internal/inventory"
	"keyrotator/internal/memdb"
	"keyrotator/internal/web"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	fixtureDir := flag.String("fixtures", "testdata/fixtures",
		"directory containing service configuration fixtures (*.json)")
	flag.Parse()

	db, err := memdb.Open("inventory")
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	repo, err := inventory.NewRepository(db)
	if err != nil {
		log.Fatalf("init repository: %v", err)
	}

	imp := importer.New(repo)
	report, err := imp.ImportDir(*fixtureDir)
	if err != nil {
		log.Printf("initial fixture import skipped: %v", err)
	} else {
		log.Printf("initial import: %d records from %d files",
			report.Upserted, len(report.Files))
	}

	mux := http.NewServeMux()
	web.New(mux, repo, imp, *fixtureDir)

	log.Printf("key rotation console listening on http://localhost%s", *addr)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatalf("http server: %v", err)
	}
}
