package api

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"diagnostic-client/internal/db"
)

type Handler struct {
	db *db.DB
}

func NewHandler(db *db.DB) *Handler {
	return &Handler{db: db}
}

func (h *Handler) GetFiles(w http.ResponseWriter, r *http.Request) {
	path, depth, err := parseFileTreeQuery(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	log.Printf("[API] Getting file tree for path: %s with depth: %d", path, depth)

	files, err := h.db.GetFileTree(r.Context(), path, depth)
	if err != nil {
		log.Printf("[API] Error getting file tree: %v", err)
		http.Error(w, "unable to retrieve files", http.StatusInternalServerError)
		return
	}

	if len(files) == 0 {
		// Return empty array instead of null
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("[]"))
		return
	}

	log.Printf("[API] Found %d files at path: %s", len(files), path)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(files); err != nil {
		log.Printf("[API] Error encoding response: %v", err)
		http.Error(w, "Error encoding response", http.StatusInternalServerError)
		return
	}
}

func (h *Handler) GetLogs(w http.ResponseWriter, r *http.Request) {
	filePath, before, err := parseLogPageQuery(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	logs, err := h.db.GetLogs(r.Context(), filePath, before, logPageSize)
	if err != nil {
		log.Printf("[API] database query failed: %v", err)
		http.Error(w, "database operation failed", http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(logs)
}

func (h *Handler) SearchLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req searchRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSearchBodyBytes)).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := req.normalize(time.Now()); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	logs, err := h.db.SearchLogs(r.Context(), req.Query, req.Files, req.StartTime, req.EndTime)
	if err != nil {
		log.Printf("[API] log search failed: %v", err)
		http.Error(w, "database operation failed", http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(logs)
}

func (h *Handler) GetNetworkMetrics(w http.ResponseWriter, r *http.Request) {
	startTime, endTime, err := parseTimeRangeQuery(r.URL.Query(), time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	protocols := r.URL.Query()["protocol"]

	packets, err := h.db.GetNetworkPacketsWithStats(r.Context(), startTime, endTime, protocols)
	if err != nil {
		log.Printf("[API] network statistics query failed: %v", err)
		http.Error(w, "database operation failed", http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(packets)
}
