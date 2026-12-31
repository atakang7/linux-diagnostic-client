package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"diagnostic-client/pkg/models"
)

// SaveNetworkPackets saves network packets in efficient batches
func (db *DB) SaveNetworkPackets(ctx context.Context, packets []models.NetworkPacket) error {
	if len(packets) == 0 {
		return nil
	}

	// PostgreSQL permits at most 65,535 bind parameters per statement.
	// Keep inserts bounded and use one transaction for all chunks.
	const maxRowsPerInsert = 1000
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("start network packet transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	for start := 0; start < len(packets); start += maxRowsPerInsert {
		end := start + maxRowsPerInsert
		if end > len(packets) {
			end = len(packets)
		}
		batch := packets[start:end]
		values := make([]string, 0, len(batch))
		args := make([]interface{}, 0, len(batch)*9)
		for i, p := range batch {
			values = append(values, rowPlaceholders(i, 9))
			args = append(args, p.Timestamp, p.Protocol, p.SrcIP, p.DstIP,
				p.SrcPort, p.DstPort, p.Length, p.PayloadSize, p.TCPFlags)
		}
		query := fmt.Sprintf(`
			INSERT INTO network_packets (
				time, protocol, src_ip, dst_ip, src_port,
				dst_port, length, payload_size, tcp_flags
			) VALUES %s`, strings.Join(values, ","))
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return fmt.Errorf("insert network packets %d-%d: %w", start, end, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit network packets: %w", err)
	}
	return nil
}

func (db *DB) GetNetworkPackets(ctx context.Context, startTime, endTime time.Time, protocols []string) ([]models.NetworkPacket, error) {
	query := `
		SELECT
			time, protocol, COALESCE(host(src_ip), ''), COALESCE(host(dst_ip), ''),
			COALESCE(src_port, 0), COALESCE(dst_port, 0),
			COALESCE(length, 0), COALESCE(payload_size, 0), COALESCE(tcp_flags, '')
		FROM network_packets
		WHERE 
			time BETWEEN $1 AND $2
			AND ($3::text[] IS NULL OR protocol = ANY($3))
		ORDER BY time DESC
		LIMIT 1000`

	rows, err := db.pool.Query(ctx, query,
		startTime, endTime, protocols)
	if err != nil {
		return nil, fmt.Errorf("query network packets: %w", err)
	}
	defer rows.Close()

	var packets []models.NetworkPacket
	for rows.Next() {
		var p models.NetworkPacket
		err := rows.Scan(
			&p.Timestamp, &p.Protocol, &p.SrcIP, &p.DstIP,
			&p.SrcPort, &p.DstPort, &p.Length, &p.PayloadSize, &p.TCPFlags,
		)
		if err != nil {
			return nil, fmt.Errorf("scan network packet: %w", err)
		}
		packets = append(packets, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error: %w", err)
	}

	return packets, nil
}

// GetNetworkPacketsWithStats retrieves network packets with aggregated statistics
func (db *DB) GetNetworkPacketsWithStats(ctx context.Context, startTime, endTime time.Time, protocols []string) (*models.NetworkStats, error) {
	const statsQuery = `
		WITH filtered_packets AS (
			SELECT * FROM network_packets
			WHERE time BETWEEN $1 AND $2
			  AND ($3::text[] IS NULL OR protocol = ANY($3))
		)
		SELECT
			COUNT(*),
			COALESCE(SUM(length), 0),
			COALESCE(AVG(length), 0)::double precision,
			COUNT(DISTINCT src_ip),
			COUNT(DISTINCT dst_ip),
			COUNT(DISTINCT protocol),
			COALESCE((
				SELECT jsonb_object_agg(protocol, packet_count)
				FROM (
					SELECT protocol, COUNT(*) AS packet_count
					FROM filtered_packets
					GROUP BY protocol
				) AS protocol_summary
			), '{}'::jsonb)
		FROM filtered_packets`

	var stats models.NetworkStats
	var protocolStatsJSON []byte
	err := db.pool.QueryRow(ctx, statsQuery, startTime, endTime, protocols).Scan(
		&stats.PacketCount,
		&stats.TotalBytes,
		&stats.AvgPacketSize,
		&stats.UniqueSources,
		&stats.UniqueDestinations,
		&stats.ProtocolCount,
		&protocolStatsJSON,
	)
	if err != nil {
		return nil, fmt.Errorf("query network stats: %w", err)
	}
	if err := json.Unmarshal(protocolStatsJSON, &stats.ProtocolStats); err != nil {
		return nil, fmt.Errorf("unmarshal protocol stats: %w", err)
	}

	stats.Packets, err = db.GetNetworkPackets(ctx, startTime, endTime, protocols)
	if err != nil {
		return nil, err
	}
	return &stats, nil
}

// GetTopNetworkStats retrieves top network statistics
func (db *DB) GetTopNetworkStats(ctx context.Context, startTime, endTime time.Time, limit int) (*models.TopNetworkStats, error) {
	query := `
		WITH time_range AS (
			SELECT * FROM network_packets
			WHERE time BETWEEN $1 AND $2
		)
		SELECT
			jsonb_build_object(
				'top_sources', (
					SELECT jsonb_object_agg(src_ip, packet_count)
					FROM (
						SELECT src_ip, COUNT(*) as packet_count
						FROM time_range
						GROUP BY src_ip
						ORDER BY COUNT(*) DESC
						LIMIT $3
					) top_sources
				),
				'top_destinations', (
					SELECT jsonb_object_agg(dst_ip, packet_count)
					FROM (
						SELECT dst_ip, COUNT(*) as packet_count
						FROM time_range
						GROUP BY dst_ip
						ORDER BY COUNT(*) DESC
						LIMIT $3
					) top_destinations
				),
				'top_protocols', (
					SELECT jsonb_object_agg(protocol, packet_count)
					FROM (
						SELECT protocol, COUNT(*) as packet_count
						FROM time_range
						GROUP BY protocol
						ORDER BY COUNT(*) DESC
						LIMIT $3
					) top_protocols
				),
				'top_ports', (
					SELECT jsonb_object_agg(port, packet_count)
					FROM (
						SELECT dst_port as port, COUNT(*) as packet_count
						FROM time_range
						GROUP BY dst_port
						ORDER BY COUNT(*) DESC
						LIMIT $3
					) top_ports
				)
			) as stats`

	var statsJSON []byte
	err := db.pool.QueryRow(ctx, query, startTime, endTime, limit).Scan(&statsJSON)
	if err != nil {
		return nil, fmt.Errorf("query top network stats: %w", err)
	}

	var stats models.TopNetworkStats
	if err := json.Unmarshal(statsJSON, &stats); err != nil {
		return nil, fmt.Errorf("unmarshal network stats: %w", err)
	}

	return &stats, nil
}
