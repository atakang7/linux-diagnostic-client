package api

import (
	"context"
	"log"
	"net/http"
	"time"
)

// pinger is the part of the database that readiness depends on.
type pinger interface {
	Ping(ctx context.Context) error
}

// liveness answers /healthz: the process is up.
func liveness(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("ok\n"))
}

// readiness answers /readyz: the database answers a ping within 2 seconds.
func readiness(db pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			log.Printf("database readiness probe failed: %v", err)
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ready\n"))
	}
}
