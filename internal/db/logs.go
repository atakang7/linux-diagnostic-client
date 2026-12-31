package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"diagnostic-client/pkg/models"

	"github.com/jackc/pgx/v5"
)

// SaveLogs efficiently saves log entries in bulk
func (db *DB) SaveLogs(ctx context.Context, logs []models.LogEntry) error {
	if len(logs) == 0 {
		return nil
	}

	valueStrings := make([]string, 0, len(logs))
	valueArgs := make([]interface{}, 0, len(logs)*5)

	for i, log := range logs {
		valueStrings = append(valueStrings, rowPlaceholders(i, 5))
		valueArgs = append(valueArgs,
			log.Filename, log.Line, log.LineNum, log.Timestamp, log.Level,
		)
	}

	query := fmt.Sprintf(`
		INSERT INTO logs (file_path, line, line_number, timestamp, level)
		VALUES %s`,
		strings.Join(valueStrings, ","))

	_, err := db.pool.Exec(ctx, query, valueArgs...)
	if err != nil {
		return fmt.Errorf("bulk insert logs: %w", err)
	}

	return nil
}

// GetLogs retrieves log entries with pagination
func (db *DB) GetLogs(ctx context.Context, filePath string, beforeTime time.Time, limit int) ([]models.LogEntry, error) {
	rows, err := db.pool.Query(ctx, `
		SELECT file_path, line, line_number, timestamp, level
		FROM logs
		WHERE file_path = $1 AND timestamp < $2
		ORDER BY timestamp DESC, line_number DESC
		LIMIT $3`,
		filePath, beforeTime, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanLogEntries(rows)
}

// SearchLogs performs full-text search on log entries
func (db *DB) SearchLogs(ctx context.Context, query string, files []string, startTime, endTime time.Time) ([]models.LogEntry, error) {
	rows, err := db.pool.Query(ctx, `
		SELECT file_path, line, line_number, timestamp, level
		FROM logs
		WHERE 
			timestamp BETWEEN $1 AND $2
			AND ($3::text[] IS NULL OR file_path = ANY($3))
			AND search_vector @@ plainto_tsquery('english', $4)
		ORDER BY timestamp DESC
		LIMIT 1000`,
		startTime, endTime, files, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanLogEntries(rows)
}

// scanLogEntries reads rows of (file_path, line, line_number, timestamp, level).
func scanLogEntries(rows pgx.Rows) ([]models.LogEntry, error) {
	var logs []models.LogEntry
	for rows.Next() {
		var l models.LogEntry
		if err := rows.Scan(
			&l.Filename, &l.Line, &l.LineNum, &l.Timestamp, &l.Level,
		); err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate logs: %w", err)
	}
	return logs, nil
}
