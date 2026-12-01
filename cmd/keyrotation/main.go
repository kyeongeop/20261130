package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"keyrotation"
)

func main() {
	address := flag.String("addr", ":8080", "HTTP listen address")
	seed := flag.Bool("seed", true, "seed a test-to-prod drift example")
	flag.Parse()

	store := rotation.NewMemoryStore()
	service := rotation.NewService(store)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if *seed {
		if err := seedDemo(ctx, service); err != nil {
			log.Fatalf("seed demo: %v", err)
		}
	}

	server := &http.Server{
		Addr:              *address,
		Handler:           rotation.NewAPI(service),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	log.Printf("key rotation console listening on %s", *address)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
	}
}

func seedDemo(ctx context.Context, service *rotation.Service) error {
	for _, environment := range []struct {
		id   string
		name string
	}{
		{id: "test", name: "Test"},
		{id: "prod", name: "Production"},
	} {
		if _, err := service.CreateEnvironment(ctx, environment.id, environment.name); err != nil {
			return err
		}
	}
	v1 := rotation.Plan{
		ID:        "plan-customer-v1",
		LineageID: "customer-key-rotation",
		Version:   1,
		Name:      "Customer key rotation",
		Steps: []rotation.PlanStep{
			{Order: 1, Action: "stage new key", DelaySeconds: 300},
			{Order: 2, Action: "promote traffic", DelaySeconds: 600},
			{Order: 3, Action: "retire old key", DelaySeconds: 900},
		},
	}
	if _, err := service.InstallPlan(ctx, "test", v1); err != nil {
		return err
	}
	if _, err := service.SyncMany(ctx, rotation.SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	}); err != nil {
		return err
	}
	if _, err := service.RotateKey(ctx, "test"); err != nil {
		return err
	}
	if _, err := service.RotateKey(ctx, "prod"); err != nil {
		return err
	}

	v2 := v1
	v2.ID = "plan-customer-v2"
	v2.Version = 2
	v2.Steps = append([]rotation.PlanStep(nil), v1.Steps...)
	v2.Steps[1].DelaySeconds = 300
	if _, err := service.InstallPlan(ctx, "test", v2); err != nil {
		return err
	}
	_, err := service.RotateKey(ctx, "test")
	return err
}
