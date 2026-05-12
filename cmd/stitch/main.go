package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

const usage = `Usage: stitch <command>

Commands:
  server start          Start the engine on :8080
  workflow list         List all workflows
  workflow get <id>     Show a workflow by ID
`

func main() {
	if len(os.Args) < 3 {
		fmt.Print(usage)
		os.Exit(1)
	}

	cmd := os.Args[1] + " " + os.Args[2]
	switch cmd {
	case "server start":
		runServer()
	case "workflow list":
		workflowList()
	case "workflow get":
		if len(os.Args) < 4 {
			fmt.Fprintln(os.Stderr, "usage: stitch workflow get <id>")
			os.Exit(1)
		}
		workflowGet(os.Args[3])
	default:
		fmt.Print(usage)
		os.Exit(1)
	}
}

func runServer() {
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

const baseURL = "http://localhost:8080"

func workflowList() {
	resp, err := http.Get(baseURL + "/v1/workflows")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v (is the server running?)\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	var workflows []map[string]any
	json.NewDecoder(resp.Body).Decode(&workflows)

	if len(workflows) == 0 {
		fmt.Println("No workflows found.")
		return
	}

	fmt.Printf("%-26s  %-20s  %s\n", "ID", "NAME", "STATUS")
	for _, wf := range workflows {
		fmt.Printf("%-26s  %-20s  %s\n", wf["ID"], wf["Name"], wf["Status"])
	}
}

func workflowGet(id string) {
	resp, err := http.Get(baseURL + "/v1/workflows/" + id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v (is the server running?)\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 404 {
		fmt.Fprintf(os.Stderr, "workflow not found: %s\n", id)
		os.Exit(1)
	}

	body, _ := io.ReadAll(resp.Body)
	var out map[string]any
	json.Unmarshal(body, &out)
	pretty, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(pretty))
}
