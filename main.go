package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	dataPath := os.Getenv("DETRULE_DATA")
	if dataPath == "" {
		dataPath = "data/store.json"
	}
	addr := os.Getenv("DETRULE_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	store, err := OpenStore(dataPath)
	if err != nil {
		log.Fatalf("初始化存储失败: %v", err)
	}
	service := NewService(store)
	handler := NewHandler(service, store)

	log.Printf("检测规则编排平台启动: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, handler.Routes()); err != nil {
		log.Fatalf("服务退出: %v", err)
	}
}
