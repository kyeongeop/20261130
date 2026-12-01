// Command server runs the key rotation console as a single process.
// It owns the HTTP API and the in-process expiration-notification
// scheduler, persisting state through database/sql and the keyfile driver.
package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"keyconsole/internal/api"
	"keyconsole/internal/engine"
	_ "keyconsole/internal/filedrv"
	"keyconsole/internal/secure"
	"keyconsole/internal/store"
)

type config struct {
	addr         string
	dataFile     string
	keyFile      string
	tickInterval time.Duration
}

func loadConfig() config {
	cfg := config{
		addr:         env("ADDR", ":8080"),
		dataFile:     env("DATA_FILE", "data/console.json"),
		keyFile:      env("MASTER_KEY_FILE", "data/master.key"),
		tickInterval: 60 * time.Second,
	}
	if raw := os.Getenv("TICK_INTERVAL_SEC"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			cfg.tickInterval = time.Duration(n) * time.Second
		}
	}
	return cfg
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	logger := log.New(os.Stdout, "keyconsole: ", log.LstdFlags|log.Lmsgprefix)
	cfg := loadConfig()

	if err := os.MkdirAll(dataDir(cfg.dataFile), 0o700); err != nil {
		logger.Fatalf("create data dir: %v", err)
	}

	masterKey, err := secure.LoadOrCreateKey(cfg.keyFile)
	if err != nil {
		logger.Fatalf("load master key: %v", err)
	}
	cipher, err := secure.NewCipher(masterKey)
	if err != nil {
		logger.Fatalf("init cipher: %v", err)
	}

	db, err := sql.Open("keyfile", cfg.dataFile)
	if err != nil {
		logger.Fatalf("open database: %v", err)
	}
	defer db.Close()

	st := store.New(db)
	if err := st.Migrate(); err != nil {
		logger.Fatalf("migrate schema: %v", err)
	}

	eng := engine.New(st, engine.LogNotifier{Logger: logger}, nil, masterKey, logger)
	handler := api.NewServer(st, eng, cipher, masterKey, logger).Handler()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go eng.Run(ctx, cfg.tickInterval)

	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Printf("listening on %s (data=%s)", cfg.addr, cfg.dataFile)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("http server: %v", err)
		}
	}()

	<-ctx.Done()
	logger.Printf("shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Printf("graceful shutdown: %v", err)
	}
}

func dataDir(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == os.PathSeparator {
			if i == 0 {
				return "/"
			}
			return path[:i]
		}
	}
	return "."
}
