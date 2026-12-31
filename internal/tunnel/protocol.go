package tunnel

import (
	"encoding/json"
)

type MessageType string

const (
	TypeMetrics MessageType = "metrics"
	TypeLogList MessageType = "log_list"
	TypeLogData MessageType = "log_data"
)

type Message struct {
	Type    MessageType     `json:"type"`
	Payload json.RawMessage `json:"payload"`
}
