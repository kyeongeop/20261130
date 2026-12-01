package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"logmask/internal/rules"
	"logmask/internal/server"
)

func main() {
	addr := flag.String("addr", envOr("MASK_ADDR", ":8080"), "HTTP 监听地址")
	file := flag.String("file", envOr("MASK_RULE_FILE", "data/rules.json"), "规则存储文件路径")
	flag.Parse()

	store, err := rules.NewStore(*file)
	if err != nil {
		log.Fatalf("加载规则失败: %v", err)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.New(store),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("日志脱敏服务已启动: http://%s (规则文件 %s)", *addr, *file)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("优雅关闭失败: %v", err)
	}
	log.Print("服务已停止")
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
