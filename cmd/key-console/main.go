package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"keyrotation/internal/console"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("console stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	dbPath := env("KEY_CONSOLE_DB_PATH", "data/key-console.db")
	store, err := console.OpenStore(dbPath)
	if err != nil {
		return err
	}
	defer store.Close()

	if err := bootstrapAdmins(context.Background(), store, logger); err != nil {
		return err
	}
	if envBool("KEY_CONSOLE_SEED_DEMO", true) {
		if err := store.SeedDemoKeys(context.Background()); err != nil {
			return err
		}
	}

	service := console.NewService(store)
	if ttl, err := envDuration("KEY_CONSOLE_APPROVAL_TTL", service.PendingTTL); err != nil {
		return err
	} else {
		service.PendingTTL = ttl
	}
	if ttl, err := envDuration("KEY_CONSOLE_EXECUTION_TTL", service.ExecutionTTL); err != nil {
		return err
	} else {
		service.ExecutionTTL = ttl
	}

	server := &http.Server{
		Addr:              env("KEY_CONSOLE_LISTEN_ADDR", "127.0.0.1:8080"),
		Handler:           console.NewServer(service, logger, envBool("KEY_CONSOLE_SECURE_COOKIES", false)).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errChan := make(chan error, 1)
	go func() {
		logger.Info("key rotation console listening", "addr", server.Addr, "database", dbPath)
		errChan <- server.ListenAndServe()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-stop:
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	case err := <-errChan:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func bootstrapAdmins(ctx context.Context, store *console.Store, logger *slog.Logger) error {
	count, err := store.UserCount(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	seeds := []console.AdminSeed{
		{Username: env("KEY_CONSOLE_ADMIN1_USERNAME", "alice")},
		{Username: env("KEY_CONSOLE_ADMIN2_USERNAME", "bob")},
	}
	passwordEnvs := []string{"KEY_CONSOLE_ADMIN1_PASSWORD", "KEY_CONSOLE_ADMIN2_PASSWORD"}
	generated := make([]bool, len(seeds))
	for i := range seeds {
		seeds[i].Password = strings.TrimSpace(os.Getenv(passwordEnvs[i]))
		if seeds[i].Password == "" {
			token, err := randomPassword()
			if err != nil {
				return err
			}
			seeds[i].Password = token
			generated[i] = true
		}
	}
	users, created, err := store.EnsureAdmins(ctx, seeds)
	if err != nil {
		return err
	}
	if !created {
		return nil
	}
	for i, user := range users {
		if generated[i] {
			logger.Warn("initial administrator created; store this one-time password securely",
				"username", user.Username, "password", seeds[i].Password)
		} else {
			logger.Info("initial administrator created", "username", user.Username)
		}
	}
	return nil
}

func randomPassword() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDuration(name string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, errors.New(name + " must be a positive Go duration")
	}
	return parsed, nil
}
