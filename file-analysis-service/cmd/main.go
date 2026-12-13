package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"vyshbuild/file-analysis-service/internal/client"
	"vyshbuild/file-analysis-service/internal/handler"
	"vyshbuild/file-analysis-service/internal/service"
	"vyshbuild/file-analysis-service/internal/storage"
)

func main() {
	port := env("PORT", "8082")
	dataDir := env("DATA_DIR", "./data/analysis")
	storingURL := env("STORING_URL", "http://localhost:8081")

	store, err := storage.New(dataDir)
	if err != nil {
		log.Fatalf("init storage: %v", err)
	}

	svc := service.New(store, client.NewStoring(storingURL))
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler.New(svc),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("file-analysis-service listening on :%s, storing %s", port, storingURL)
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
