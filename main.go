package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"keyrotationconsole/internal/rotation"
	"keyrotationconsole/internal/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "directory for SQLite and master-key files")
	flag.Parse()

	ctx := context.Background()
	store, err := rotation.OpenStore(ctx, *dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()

	service := rotation.NewService(store)
	if err := service.RecoverInterrupted(ctx); err != nil {
		log.Fatalf("recover interrupted rotation: %v", err)
	}
	maintenanceCtx, stopMaintenance := context.WithCancel(context.Background())
	defer stopMaintenance()
	go runMaintenance(maintenanceCtx, service)

	server := &http.Server{
		Addr:              *addr,
		Handler:           web.New(service).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-shutdown
		stopMaintenance()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	fmt.Printf("密钥轮换控制台: http://%s\n", *addr)
	fmt.Printf("数据目录: %s\n", *dataDir)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func runMaintenance(ctx context.Context, service *rotation.Service) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := service.FinalizeDue(ctx); err != nil {
				log.Printf("observation maintenance: %v", err)
			}
		}
	}
}
