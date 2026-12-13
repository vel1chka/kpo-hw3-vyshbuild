package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"vyshbuild/api-gateway/internal/client"
	"vyshbuild/api-gateway/internal/handler"
	"vyshbuild/api-gateway/internal/service"
)

func main() {
	port := env("PORT", "8080")
	storingURL := env("STORING_URL", "http://localhost:8081")
	analysisURL := env("ANALYSIS_URL", "http://localhost:8082")

	storing := client.New(storingURL)
	analysis := client.New(analysisURL)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler.New(service.New(storing, analysis), storing, analysis),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("api-gateway listening on :%s", port)
	log.Printf("storing: %s, analysis: %s", storingURL, analysisURL)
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
