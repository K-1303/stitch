package main

import (
	"context"
	"fmt"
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

const usage = `Usage: stitch server start [--port PORT] [--db PATH]

Start the Stitch workflow engine (default: :8080, stitch.db)
`

func main() {
	if len(os.Args) < 3 || os.Args[1]+" "+os.Args[2] != "server start" {
		fmt.Print(usage)
		os.Exit(1)
	}

	port := "8080"
	dbPath := "stitch.db"
	for i := 3; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--port":
			if i+1 < len(os.Args) {
				port = os.Args[i+1]
				i++
			}
		case "--db":
			if i+1 < len(os.Args) {
				dbPath = os.Args[i+1]
				i++
			}
		}
	}
	runServer(port, dbPath)
}

func runServer(port, dbPath string) {
	database, err := db.Open(dbPath)
	if err != nil {
		slog.Error("failed to open db", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	slog.Info("db ready", "path", dbPath)

	h := &api.Handler{DB: database}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/workflows", h.CreateWorkflow)
	mux.HandleFunc("GET /v1/workflows", h.ListWorkflows)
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

	addr := ":" + port
	srv := &http.Server{Addr: addr, Handler: mux}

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

	slog.Info("stitch listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}
