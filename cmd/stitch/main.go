package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/stitch-eng/stitch/internal/api"
	"github.com/stitch-eng/stitch/internal/db"
	"github.com/stitch-eng/stitch/internal/engine"
	slog "github.com/stitch-eng/stitch/internal/log"
)

func main() {
	database, err := db.Open("stitch.db")
	if err != nil {
		slog.Error("failed to open db", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	slog.Info("db ready")

	h := &api.Handler{DB: database}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/workflows", h.CreateWorkflow)
	mux.HandleFunc("GET /v1/workflows/{id}", h.GetWorkflow)
	mux.HandleFunc("POST /v1/workers/poll", h.PollTask)
	mux.HandleFunc("POST /v1/tasks/{id}/complete", h.CompleteTask)
	mux.HandleFunc("POST /v1/tasks/{id}/fail", h.FailTask)
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go engine.RunScheduler(ctx, database)

	srv := &http.Server{Addr: ":8080", Handler: mux}

	// Graceful shutdown: SIGINT/SIGTERM → drain connections → stop scheduler.
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		sig := <-sigCh

		slog.Info("shutdown signal received", "signal", sig.String())

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer shutdownCancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("http shutdown error", "error", err)
		}
		cancel()
		slog.Info("shutdown complete")
	}()

	slog.Info("stitch listening", "addr", ":8080")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}
