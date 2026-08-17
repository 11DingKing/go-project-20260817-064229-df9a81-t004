package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"euroautofund/internal/audit"
	"euroautofund/internal/auth"
	"euroautofund/internal/service"
	"euroautofund/internal/store"
	"euroautofund/internal/transport"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "59027"
	}
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "/tmp/euroautofund.json"
	}

	st := store.New(dbPath)
	authService := auth.New(st)
	if err := authService.SeedUsers(); err != nil {
		log.Printf("seed users: %v", err)
	}
	svc := service.New(st)
	auditSvc := audit.New(st)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bp := service.NewBackgroundProcessor(svc)
	go bp.Start(ctx)

	h := transport.New(svc, authService, auditSvc)
	server := &http.Server{
		Addr:         ":" + port,
		Handler:      h.Routes(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("shutting down...")
		cancel()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		server.Shutdown(shutdownCtx)
	}()

	log.Printf("euroautofund server listening on :%s", port)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
	log.Println("server stopped")
}
