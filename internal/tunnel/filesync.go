package tunnel

// File inventory sync: keeps the database and an in-memory cache in step
// with the log_list messages sent by the agent.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"diagnostic-client/pkg/models"
)

// FileCache maintains an in-memory cache of the current file state
type FileCache struct {
	files map[string]models.FileNode
	count int
	mutex sync.RWMutex
}

// initializeFileCache loads the initial file state from the database
func (h *Handler) initializeFileCache() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	files, err := h.db.GetAllFiles(ctx)
	if err != nil {
		log.Printf("[TUNNEL] Error initializing file cache: %v", err)
		return
	}

	h.fileCache.mutex.Lock()
	defer h.fileCache.mutex.Unlock()

	for _, file := range files {
		h.fileCache.files[file.Path] = file
	}
	h.fileCache.count = len(files)

	log.Printf("[TUNNEL] Initialized file cache with %d files", len(files))
}

// handleFileList processes incoming file lists efficiently
func (h *Handler) handleFileList(ctx context.Context, payload json.RawMessage) error {
	var newFiles []models.FileNode
	if err := json.Unmarshal(payload, &newFiles); err != nil {
		return fmt.Errorf("unmarshal file list: %w", err)
	}

	changes := h.detectFileChanges(newFiles)
	if changes.isEmpty() {
		return nil
	}

	if err := h.applyFileChanges(ctx, changes); err != nil {
		return fmt.Errorf("apply file changes: %w", err)
	}

	h.notifyFileChanges(changes)
	return nil
}

type fileChanges struct {
	added   []models.FileNode
	updated []models.FileNode
	deleted []string
}

func (fc *fileChanges) isEmpty() bool {
	return len(fc.added) == 0 && len(fc.updated) == 0 && len(fc.deleted) == 0
}

func (h *Handler) detectFileChanges(newFiles []models.FileNode) *fileChanges {
	h.fileCache.mutex.RLock()
	defer h.fileCache.mutex.RUnlock()
	return diffFiles(h.fileCache.files, newFiles)
}

// diffFiles compares the cached inventory with a new file list from the
// agent and classifies each path as added, updated or deleted.
func diffFiles(current map[string]models.FileNode, newFiles []models.FileNode) *fileChanges {
	changes := &fileChanges{
		added:   make([]models.FileNode, 0),
		updated: make([]models.FileNode, 0),
		deleted: make([]string, 0),
	}

	// Create map of new files
	newFileMap := make(map[string]models.FileNode, len(newFiles))
	for _, file := range newFiles {
		newFileMap[file.Path] = file
	}

	// Find updates and deletions
	for path, existingFile := range current {
		if newFile, exists := newFileMap[path]; exists {
			if isFileChanged(existingFile, newFile) {
				changes.updated = append(changes.updated, newFile)
			}
			delete(newFileMap, path)
		} else {
			changes.deleted = append(changes.deleted, path)
		}
	}

	// Remaining files are new
	for _, file := range newFileMap {
		changes.added = append(changes.added, file)
	}

	return changes
}

func (h *Handler) applyFileChanges(ctx context.Context, changes *fileChanges) error {
	if len(changes.deleted) > 0 {
		if err := h.db.DeleteFiles(ctx, changes.deleted); err != nil {
			return fmt.Errorf("delete files: %w", err)
		}
	}

	if len(changes.added) > 0 {
		if err := h.db.SaveFiles(ctx, changes.added); err != nil {
			return fmt.Errorf("save new files: %w", err)
		}
	}

	if len(changes.updated) > 0 {
		if err := h.db.UpdateFiles(ctx, changes.updated); err != nil {
			return fmt.Errorf("update files: %w", err)
		}
	}

	// Update cache
	h.updateFileCache(changes)

	log.Printf("[TUNNEL] File changes processed: +%d -%d ~%d",
		len(changes.added), len(changes.deleted), len(changes.updated))

	return nil
}

func (h *Handler) updateFileCache(changes *fileChanges) {
	h.fileCache.mutex.Lock()
	defer h.fileCache.mutex.Unlock()

	// Apply deletions
	for _, path := range changes.deleted {
		delete(h.fileCache.files, path)
	}

	// Apply additions and updates
	for _, file := range append(changes.added, changes.updated...) {
		h.fileCache.files[file.Path] = file
	}

	h.fileCache.count = len(h.fileCache.files)
}

func (h *Handler) notifyFileChanges(changes *fileChanges) {
	// Notify about new and updated files
	for _, file := range append(changes.added, changes.updated...) {
		select {
		case h.fileUpdateCh <- file:
		default:
			// Skip notification if channel is full
		}
	}
}

// isFileChanged reports whether metadata the client stores has changed.
func isFileChanged(a, b models.FileNode) bool {
	return a.ModTime != b.ModTime ||
		a.Size != b.Size ||
		a.IsDirectory != b.IsDirectory ||
		a.IsGzipped != b.IsGzipped
}
