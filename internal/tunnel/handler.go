package tunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sync"
	"time"

	"diagnostic-client/internal/config"
	"diagnostic-client/internal/db"
	"diagnostic-client/pkg/models"
)

type Handler struct {
	cfg             *config.Config
	db              *db.DB
	networkStreamCh chan []models.NetworkPacket
	logStreamCh     chan models.LogEntry
	fileUpdateCh    chan models.FileNode
	fileCache       *FileCache

	// Network packet batching
	batchMutex    sync.Mutex
	networkBatch  []models.NetworkPacket
	lastBatchTime time.Time

	// Shutdown coordination
	shutdownOnce sync.Once
	shutdownCh   chan struct{}
}

func NewHandler(cfg *config.Config, db *db.DB) *Handler {
	h := &Handler{
		cfg:             cfg,
		db:              db,
		networkStreamCh: make(chan []models.NetworkPacket, cfg.NetworkBufferSize),
		logStreamCh:     make(chan models.LogEntry, cfg.LogBufferSize),
		fileUpdateCh:    make(chan models.FileNode, 2000),
		networkBatch:    make([]models.NetworkPacket, 0, cfg.BatchSize),
		lastBatchTime:   time.Now(),
		shutdownCh:      make(chan struct{}),
		fileCache: &FileCache{
			files: make(map[string]models.FileNode),
		},
	}

	go h.initializeFileCache()
	go h.periodicNetworkFlush()

	return h
}

func (h *Handler) HandleConnection(ctx context.Context, conn net.Conn) {
	log.Printf("[TUNNEL] New agent connection from %s", conn.RemoteAddr())
	defer conn.Close()

	decoder := json.NewDecoder(conn)

	for {
		select {
		case <-ctx.Done():
			return
		case <-h.shutdownCh:
			return
		default:
			var msg Message
			if err := decoder.Decode(&msg); err != nil {
				if ctx.Err() == nil {
					log.Printf("[TUNNEL] Error decoding message: %v", err)
				}
				return
			}

			if err := h.processMessage(ctx, msg); err != nil {
				log.Printf("[TUNNEL] Error processing message: %v", err)
			}
		}
	}
}

func (h *Handler) processMessage(ctx context.Context, msg Message) error {
	switch msg.Type {
	case TypeMetrics:
		return h.handleMetrics(ctx, msg.Payload)
	case TypeLogList:
		return h.handleFileList(ctx, msg.Payload)
	case TypeLogData:
		return h.handleLogData(ctx, msg.Payload)
	default:
		return fmt.Errorf("unknown message type: %s", msg.Type)
	}
}

// Channel accessors
func (h *Handler) NetworkStream() <-chan []models.NetworkPacket {
	return h.networkStreamCh
}

func (h *Handler) LogStream() <-chan models.LogEntry {
	return h.logStreamCh
}

func (h *Handler) FileUpdates() <-chan models.FileNode {
	return h.fileUpdateCh
}

// Close handles graceful shutdown
func (h *Handler) Close() {
	h.shutdownOnce.Do(func() {
		close(h.shutdownCh)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.flushNetworkBatch(ctx); err != nil {
			log.Printf("[TUNNEL] Final network flush failed: %v", err)
		}

		// Producers may still be finishing requests while listeners shut down.
		// Leave event channels open; the WebSocket fan-out has its own stop signal.
	})
}
