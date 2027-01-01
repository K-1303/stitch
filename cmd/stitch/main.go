package main

import (
    "context"
    "encoding/json"
    "fmt"
    "net/http"
    "os"
    "os/signal"
    "syscall"
    "time"

    "github.com/stitch-eng/stitch/internal/api"
    "github.com/stitch-eng/stitch/internal/crypto"
    "github.com/stitch-eng/stitch/internal/engine"
    slog "github.com/stitch-eng/stitch/internal/log"
    "github.com/stitch-eng/stitch/internal/store"
)

func main() {
    if len(os.Args) < 2 {
        printUsage()
        os.Exit(1)
    }

    cmd := os.Args[1]
    switch cmd {
    case "server":
        if len(os.Args) < 3 || os.Args[2] != "start" {
            fmt.Println("Usage: stitch server start [options]")
            os.Exit(1)
        }
        runServerCmd()
    default:
        printUsage()
        os.Exit(1)
    }
}

func printUsage() {
    fmt.Println(`Stitch CLI

Usage:
  stitch server start        Start the Stitch server

Environment Variables:
  STITCH_PORT                Listen port (default: 8080)
  STITCH_DB                  SQLite database path (default: stitch.db)
  STITCH_ADMIN_KEY           Bootstrap admin API key (auth enabled) or unset for local dev mode`)
}

func runServerCmd() {
    port := os.Getenv("STITCH_PORT")
    if port == "" {
        port = "8080"
    }
    dbPath := os.Getenv("STITCH_DB")
    if dbPath == "" {
        dbPath = "stitch.db"
    }
    adminKey := os.Getenv("STITCH_ADMIN_KEY")
    logLevel := os.Getenv("STITCH_LOG_LEVEL")
    if logLevel == "" {
        logLevel = "info"
    }
    shutdownTimeoutStr := os.Getenv("STITCH_SHUTDOWN_TIMEOUT")
    shutdownTimeout := 15 * time.Second
    if shutdownTimeoutStr != "" {
        if d, err := time.ParseDuration(shutdownTimeoutStr); err == nil {
            shutdownTimeout = d
        } else {
            fmt.Printf("invalid STITCH_SHUTDOWN_TIMEOUT: %v, using default 15s\n", err)
        }
    }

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

    slog.SetLevel(logLevel)

    runServer(port, dbPath, adminKey, shutdownTimeout)
}

func runServer(port, dbPath, adminKey string, shutdownTimeout time.Duration) {
    database, err := store.Open(dbPath)
    if err != nil {
        slog.Error("failed to open db", "error", err)
        os.Exit(1)
    }
    defer database.Close()

    slog.Info("db ready", "path", dbPath)

    // Bootstrap admin key if configured.
    if adminKey != "" {
        hash := crypto.SHA256Hex(adminKey)
        _, err := database.LookupTenantByKeyHash(context.Background(), hash)
        if err == nil {
            bootstrapKey := &store.APIKey{
                ID:       "key_bootstrap",
                KeyHash:  hash,
                TenantID: "admin",
                Name:     "bootstrap",
            }
            if err := database.CreateAPIKey(context.Background(), bootstrapKey); err != nil {
                slog.Error("failed to bootstrap admin key", "error", err)
                os.Exit(1)
            }
            slog.Info("admin key bootstrapped", "tenant_id", "admin")
        } else {
            slog.Info("admin key already exists, skipping bootstrap")
        }
    }

    h := &api.Handler{Store: database, AdminKey: adminKey}

    mux := http.NewServeMux()

    mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusInternalServerError)
        json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
    })

    // Authenticated routes — wrapped by AuthMiddleware.
    authedMux := http.NewServeMux()
    authedMux.HandleFunc("POST /v1/workflows", h.CreateWorkflow)
    authedMux.HandleFunc("GET /v1/workflows/{id}", h.GetWorkflow)
    authedMux.HandleFunc("POST /v1/workflows/{id}/cancel", h.CancelWorkflow)
    authedMux.HandleFunc("POST /v1/workers/poll", h.PollTask)
    authedMux.HandleFunc("POST /v1/tasks/{id}/complete", h.CompleteTask)
    authedMux.HandleFunc("POST /v1/tasks/{id}/fail", h.FailTask)
    authedMux.HandleFunc("POST /v1/admin/api-keys", h.CreateAPIKey)
    authedMux.HandleFunc("GET /v1/admin/api-keys", h.ListAPIKeys)
    authedMux.HandleFunc("DELETE /v1/admin/api-keys/{id}", h.DeleteAPIKey)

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

        shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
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
