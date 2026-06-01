package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"knowguard-agent/internal/config"
	"knowguard-agent/internal/httpapi"
	"knowguard-agent/internal/observability"
	"knowguard-agent/internal/repository"
	"knowguard-agent/internal/service"
)

func main() {
	cfg := config.Load()
	shutdownOtel, err := observability.Init(context.Background(), "knowguard-go")
	if err != nil {
		log.Printf("otel init failed: %v", err)
	}
	defer shutdownOtel()

	pool, err := repository.OpenPostgres(context.Background(), cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres connect failed: %v", err)
	}
	defer pool.Close()
	if err := repository.Migrate(context.Background(), pool, cfg.EmbeddingDimensions); err != nil {
		log.Fatalf("postgres migrate failed: %v", err)
	}

	redisClient := repository.OpenRedis(cfg.RedisAddr, cfg.RedisPassword)
	defer redisClient.Close()

	repo := repository.New(pool)
	services := service.NewContainer(cfg, repo, redisClient)
	router := httpapi.NewRouter(cfg, services)

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("KnowGuard Go/Gin server listening on %s", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server failed: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}
