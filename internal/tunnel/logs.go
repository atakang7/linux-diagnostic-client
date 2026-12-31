package tunnel

import (
	"context"
	"encoding/json"
	"fmt"

	"diagnostic-client/pkg/models"
)

// handleLogData processes log entries
func (h *Handler) handleLogData(ctx context.Context, payload json.RawMessage) error {
	var logs []models.LogEntry
	if err := json.Unmarshal(payload, &logs); err != nil {
		return fmt.Errorf("unmarshal logs: %w", err)
	}

	if err := h.db.SaveLogs(ctx, logs); err != nil {
		return fmt.Errorf("save logs: %w", err)
	}

	// Stream logs to subscribers
	for _, entry := range logs {
		select {
		case h.logStreamCh <- entry:
		default:
			// Skip if channel is full
		}
	}

	return nil
}
