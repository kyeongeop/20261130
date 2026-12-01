// Command secretrotation runs the secret rotation dependency console.
// It is a single Go process built only on the standard library.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"secretrotation/internal/httpapi"
	"secretrotation/internal/store"

	_ "secretrotation/internal/filedb"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	data := flag.String("data", "data/evidence.json", "filedb evidence file")
	reset := flag.Bool("reset", false, "wipe stored evidence before starting")
	flag.Parse()

	if err := os.MkdirAll(fileDir(*data), 0o755); err != nil {
		log.Fatalf("create data directory: %v", err)
	}
	st, err := store.Open(*data)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	if *reset {
		if err := st.Reset(); err != nil {
			log.Fatalf("reset store: %v", err)
		}
		log.Print("evidence store reset")
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.NewServer(st),
		ReadHeaderTimeout: 5 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		log.Printf("secret rotation console listening on %s", *addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()
	<-stop
	log.Print("shutdown signal received")
}

func fileDir(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == os.PathSeparator {
			return path[:i]
		}
	}
	return "."
}
