package main

import (
	"log"
	"net/http"

	"github.com/stitch-eng/stitch/internal/api"
	"github.com/stitch-eng/stitch/internal/db"
	"github.com/stitch-eng/stitch/internal/engine"
)

func main() {
	database, err := db.Open("stitch.db")
	if err != nil {
		log.Fatalf("failed to open db: %v", err)
	}
	defer database.Close()

	log.Println("db ready")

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

	go engine.RunScheduler(database)

	log.Println("stitch listening on :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}
