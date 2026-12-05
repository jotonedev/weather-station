package timestorage

import (
	"context"
	"strings"
	"time"

	duckdb "weather-station/database/client"

	"go.uber.org/zap"
)

// Repository persists raw weather readings to the embedded DuckDB weather table.
type Repository struct {
	client *duckdb.Client
	log    *zap.Logger
}

func New(client *duckdb.Client, log *zap.Logger) *Repository {
	return &Repository{client: client, log: log}
}

const insertReadingSQL = `INSERT INTO weather (
	node_id, ts,
	wind_speed, wind_angle, raw_wind_speed, raw_wind_angle,
	temperature, humidity, pressure,
	rain_1h, rain_24h, rain_rate,
	pm1_0, pm2_5, pm10_0,
	anemo_status, anemo_agc, anemo_agc_variance,
	vane_status, vane_agc, vane_agc_variance,
	rain_status, rain_agc, rain_agc_variance,
	health_flags, reset_reason, boot_count,
	ack_rssi, ack_lqi, rx_rssi, rx_lqi, buffer_dropped
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;`

// StoreReadings inserts readings into the weather table and returns the number of rows written.
func (r *Repository) StoreReadings(ctx context.Context, readings []Reading) (int64, error) {
	if len(readings) == 0 {
		return 0, nil
	}

	tx, err := r.client.DB().BeginTx(ctx, nil)
	if err != nil {
		r.log.Error("failed to start transaction for weather readings", zap.Error(err))
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, insertReadingSQL)
	if err != nil {
		r.log.Error("failed to prepare insert statement for weather readings", zap.Error(err))
		return 0, err
	}
	defer func() { _ = stmt.Close() }()

	var stored int64
	for _, reading := range readings {
		vals := extractValues(reading)
		res, err := stmt.ExecContext(ctx, vals...)
		if err != nil {
			r.log.Error("failed to exec insert for reading", zap.String("node_id", reading.NodeID), zap.Error(err))
			return 0, err
		}
		// ON CONFLICT DO NOTHING skips rows whose (node_id, ts) already exists, and
		// RowsAffected reports 0 for those, so stored counts rows actually written.
		written, err := res.RowsAffected()
		if err != nil {
			r.log.Error("failed to read affected rows for reading", zap.String("node_id", reading.NodeID), zap.Error(err))
			return 0, err
		}
		stored += written
	}

	if err := tx.Commit(); err != nil {
		r.log.Error("failed to commit transaction for weather readings", zap.Error(err))
		return 0, err
	}

	r.log.Debug("stored weather readings", zap.Int64("stored", stored))
	return stored, nil
}

// readingColumns lists the SELECT columns, mirroring weatherColumns order.
var readingColumns = strings.Join(weatherColumns, ", ")

// GetReadings returns raw readings for a node within an inclusive time range, oldest first.
func (r *Repository) GetReadings(ctx context.Context, nodeID string, start, end time.Time) ([]Reading, error) {
	query := `SELECT ` + readingColumns + `
		FROM weather WHERE node_id = ? AND ts >= ? AND ts <= ?
		ORDER BY ts ASC`

	rows, err := r.client.DB().QueryContext(ctx, query, nodeID, start, end)
	if err != nil {
		r.log.Error("failed to query weather readings", zap.String("node_id", nodeID), zap.Error(err))
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var readings []Reading
	for rows.Next() {
		reading, err := scanReading(rows)
		if err != nil {
			r.log.Error("failed to scan weather reading", zap.String("node_id", nodeID), zap.Error(err))
			return nil, err
		}
		readings = append(readings, reading)
	}
	if err := rows.Err(); err != nil {
		r.log.Error("error reading weather rows", zap.String("node_id", nodeID), zap.Error(err))
		return nil, err
	}
	return readings, nil
}

// GetLatestReadings returns the most recent raw readings for a node, newest first, up to limit rows.
func (r *Repository) GetLatestReadings(ctx context.Context, nodeID string, limit int) ([]Reading, error) {
	query := `SELECT ` + readingColumns + `
		FROM weather WHERE node_id = ?
		ORDER BY ts DESC
		LIMIT ?`

	rows, err := r.client.DB().QueryContext(ctx, query, nodeID, limit)
	if err != nil {
		r.log.Error("failed to query latest weather readings", zap.String("node_id", nodeID), zap.Error(err))
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var readings []Reading
	for rows.Next() {
		reading, err := scanReading(rows)
		if err != nil {
			r.log.Error("failed to scan latest weather reading", zap.String("node_id", nodeID), zap.Error(err))
			return nil, err
		}
		readings = append(readings, reading)
	}
	if err := rows.Err(); err != nil {
		r.log.Error("error reading latest weather rows", zap.String("node_id", nodeID), zap.Error(err))
		return nil, err
	}
	return readings, nil
}

// GetLatestReadingsByNode returns the most recent reading for every node, ordered by node ID.
func (r *Repository) GetLatestReadingsByNode(ctx context.Context) ([]Reading, error) {
	query := `SELECT ` + readingColumns + `
		FROM weather
		QUALIFY row_number() OVER (PARTITION BY node_id ORDER BY ts DESC) = 1
		ORDER BY node_id ASC`

	rows, err := r.client.DB().QueryContext(ctx, query)
	if err != nil {
		r.log.Error("failed to query latest weather readings by node", zap.Error(err))
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var readings []Reading
	for rows.Next() {
		reading, err := scanReading(rows)
		if err != nil {
			r.log.Error("failed to scan latest weather reading by node", zap.Error(err))
			return nil, err
		}
		readings = append(readings, reading)
	}
	if err := rows.Err(); err != nil {
		r.log.Error("error reading latest weather rows by node", zap.Error(err))
		return nil, err
	}
	return readings, nil
}

// ListReadingNodeIDs returns the distinct node IDs that have stored readings, ordered by node ID.
func (r *Repository) ListReadingNodeIDs(ctx context.Context) ([]string, error) {
	const query = `SELECT DISTINCT node_id FROM weather ORDER BY node_id ASC`

	rows, err := r.client.DB().QueryContext(ctx, query)
	if err != nil {
		r.log.Error("failed to query distinct reading node ids", zap.Error(err))
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var nodeIDs []string
	for rows.Next() {
		var nodeID string
		if err := rows.Scan(&nodeID); err != nil {
			r.log.Error("failed to scan reading node id", zap.Error(err))
			return nil, err
		}
		nodeIDs = append(nodeIDs, nodeID)
	}
	if err := rows.Err(); err != nil {
		r.log.Error("error reading reading node id rows", zap.Error(err))
		return nil, err
	}
	return nodeIDs, nil
}
