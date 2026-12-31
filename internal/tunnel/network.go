package tunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"diagnostic-client/pkg/models"
)

// handleMetrics processes network metrics
func (h *Handler) handleMetrics(ctx context.Context, payload json.RawMessage) error {
	var metrics struct {
		Timestamp string                 `json:"timestamp"`
		Packets   []models.NetworkPacket `json:"packets"`
	}
	if err := json.Unmarshal(payload, &metrics); err != nil {
		return fmt.Errorf("unmarshal metrics: %w", err)
	}

	h.batchMutex.Lock()
	h.networkBatch = append(h.networkBatch, metrics.Packets...)
	currentSize := len(h.networkBatch)
	h.batchMutex.Unlock()

	if currentSize >= h.cfg.BatchSize {
		return h.flushNetworkBatch(ctx)
	}
	return nil
}

// periodicNetworkFlush ensures network batches are flushed periodically
func (h *Handler) periodicNetworkFlush() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-h.shutdownCh:
			return
		case <-ticker.C:
			if err := h.flushNetworkBatch(context.Background()); err != nil {
				log.Printf("[TUNNEL] Error flushing network batch: %v", err)
			}
		}
	}
}

func (h *Handler) flushNetworkBatch(ctx context.Context) error {
	h.batchMutex.Lock()
	if len(h.networkBatch) == 0 {
		h.batchMutex.Unlock()
		return nil
	}

	batch := h.networkBatch
	h.networkBatch = make([]models.NetworkPacket, 0, h.cfg.BatchSize)
	h.lastBatchTime = time.Now()
	h.batchMutex.Unlock()

	// Save to database
	if err := h.db.SaveNetworkPackets(ctx, batch); err != nil {
		// Preserve undelivered data for the next flush attempt.
		h.batchMutex.Lock()
		h.networkBatch = append(batch, h.networkBatch...)
		h.batchMutex.Unlock()
		return fmt.Errorf("save network batch: %w", err)
	}

	// Stream to subscribers
	select {
	case h.networkStreamCh <- batch:
	default:
		log.Printf("[TUNNEL] Network stream channel full, dropped %d packets", len(batch))
	}

	return nil
}
