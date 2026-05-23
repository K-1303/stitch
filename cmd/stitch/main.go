package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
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

const usage = `Usage: stitch server start [--port PORT] [--db PATH] [--admin-key KEY]

Start the Stitch workflow engine (default: :8080, stitch.db)

Options:
  --port       Listen port (default: 8080)
  --db         SQLite database path (default: stitch.db)
  --admin-key  Bootstrap admin API key. Also configurable via STITCH_ADMIN_KEY env var.
               When set, all /v1/ endpoints require a valid Authorization: Bearer <key> header.
               When unset, auth is disabled (local dev mode).
`

func main() {
	if len(os.Args) < 3 || os.Args[1]+" "+os.Args[2] != "server start" {
		fmt.Print(usage)
		os.Exit(1)
	}

	port := "8080"
	dbPath := "stitch.db"
	adminKey := ""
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
		case "--admin-key":
			if i+1 < len(os.Args) {
				adminKey = os.Args[i+1]
				i++
			}
		}
	}

	// Env var fallback for admin key.
	if adminKey == "" {
		adminKey = os.Getenv("STITCH_ADMIN_KEY")
	}

	runServer(port, dbPath, adminKey)
}

// sha256Hex returns the lowercase hex-encoded SHA-256 hash of s.
func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}


func runServer(port, dbPath, adminKey string) {
	database, err := db.Open(dbPath)
	if err != nil {
		slog.Error("failed to open db", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	slog.Info("db ready", "path", dbPath)

	// Bootstrap admin key if configured.
	if adminKey != "" {
		hash := sha256Hex(adminKey)
		// Check if this key hash already exists (idempotent).
		_, err := db.LookupTenantByKeyHash(database, hash)
		if err != nil {
			// Key doesn't exist yet — create it.
			bootstrapKey := &db.APIKey{
				ID:       "key_bootstrap",
				KeyHash:  hash,
				TenantID: "admin",
				Name:     "bootstrap",
			}
			if err := db.CreateAPIKey(database, bootstrapKey); err != nil {
				slog.Error("failed to bootstrap admin key", "error", err)
				os.Exit(1)
			}
			slog.Info("admin key bootstrapped", "tenant_id", "admin")
		} else {
			slog.Info("admin key already exists, skipping bootstrap")
		}
	}

	h := &api.Handler{DB: database, AdminKey: adminKey}

	mux := http.NewServeMux()

	// Health endpoint — unauthenticated (load balancers need it).
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// Authenticated routes — wrapped by AuthMiddleware.
	authedMux := http.NewServeMux()
	authedMux.HandleFunc("POST /v1/workflows", h.CreateWorkflow)
	authedMux.HandleFunc("GET /v1/workflows/{id}", h.GetWorkflow)
	authedMux.HandleFunc("POST /v1/workers/poll", h.PollTask)
	authedMux.HandleFunc("POST /v1/tasks/{id}/complete", h.CompleteTask)
	authedMux.HandleFunc("POST /v1/tasks/{id}/fail", h.FailTask)
	authedMux.HandleFunc("POST /v1/admin/api-keys", h.CreateAPIKey)

	mux.Handle("/v1/", h.AuthMiddleware(authedMux))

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

	if adminKey != "" {
		slog.Info("stitch listening (auth enabled)", "addr", addr)
	} else {
		slog.Info("stitch listening (auth disabled, local mode)", "addr", addr)
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}
