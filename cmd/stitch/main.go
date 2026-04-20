package main

import (
	"log"
	"net/http"

	"github.com/stitch-eng/stitch/internal/api"
	"github.com/stitch-eng/stitch/internal/db"
)

func main() {
	database, err := db.Open("stitch.db")
	if err != nil {
		log.Fatalf("failed to open db: %v", err)
	}
	defer database.Close()

	log.Println("db ready")

	mux := http.NewServeMux()

	mux.HandleFunc("POST /v1/workflows", api.CreateWorkflow)
	mux.HandleFunc("GET /v1/workflows/{id}", api.GetWorkflow)

	mux.HandleFunc("POST /v1/workers/poll", api.PollTask)
	mux.HandleFunc("POST /v1/tasks/{id}/complete", api.CompleteTask)
	mux.HandleFunc("POST /v1/tasks/{id}/fail", api.FailTask)

	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	log.Println("stitch listening on :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}
