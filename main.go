package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	dataPath := os.Getenv("RULEPKG_DATA")
	if dataPath == "" {
		dataPath = "data/state.json"
	}
	addr := os.Getenv("RULEPKG_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	store, err := openStore(dataPath)
	if err != nil {
		log.Fatalf("打开状态存储失败: %v", err)
	}
	log.Printf("规则包发布服务监听 %s，状态文件 %s", addr, dataPath)
	log.Fatal(http.ListenAndServe(addr, newServer(store)))
}
