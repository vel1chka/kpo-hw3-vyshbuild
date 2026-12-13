package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"vyshbuild/file-storing-service/internal/handler"
	"vyshbuild/file-storing-service/internal/service"
	"vyshbuild/file-storing-service/internal/storage"
)

func main() {
	port := env("PORT", "8081")
	dataDir := env("DATA_DIR", "./data/store")

	store, err := storage.New(dataDir)
	if err != nil {
		log.Fatalf("init storage: %v", err)
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler.New(service.New(store)),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("file-storing-service listening on :%s, data dir %s", port, dataDir)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
