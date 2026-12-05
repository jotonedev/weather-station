package nodecoords

import (
	"context"

	"weather-station/common/errs"
	duckdb "weather-station/database/client"
	"weather-station/database/repository/prediction"

	"go.uber.org/zap"
)

// Repository persists node coordinate metadata to the embedded DuckDB node_coordinates table.
type Repository struct {
	client      *duckdb.Client
	predictions *prediction.Repository
	log         *zap.Logger
}

func New(client *duckdb.Client, predictions *prediction.Repository, log *zap.Logger) *Repository {
	return &Repository{client: client, predictions: predictions, log: log}
}

// UpsertNodeCoordinates inserts or updates node coordinate rows keyed by node_id and returns rows affected.
func (r *Repository) UpsertNodeCoordinates(ctx context.Context, nodes []NodeCoordinates) (int64, error) {
	if len(nodes) == 0 {
		return 0, nil
	}

	var total int64
	const upsert = `INSERT INTO node_coordinates (node_id, latitude, longitude, elevation_m, location_name)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (node_id) DO UPDATE
		SET latitude = EXCLUDED.latitude,
			longitude = EXCLUDED.longitude,
			elevation_m = EXCLUDED.elevation_m,
			location_name = EXCLUDED.location_name;`

	for _, node := range nodes {
		res, err := r.client.DB().ExecContext(ctx, upsert, node.NodeID, node.Latitude, node.Longitude, node.ElevationM, node.LocationName)
		if err != nil {
			return total, errs.Wrap(errs.CodeInternal, "upsert node coordinates", err)
		}
		affected, _ := res.RowsAffected()
		total += affected
	}
	r.log.Debug("upserted node coordinates", zap.Int64("nodes", total))
	return total, nil
}

// GetNodeCoordinates retrieves coordinates for a node.
func (r *Repository) GetNodeCoordinates(ctx context.Context, nodeID string) (*NodeCoordinates, error) {
	const query = `SELECT node_id, latitude, longitude, elevation_m, location_name
		FROM node_coordinates WHERE node_id = ? LIMIT 1`

	rows, err := r.client.DB().QueryContext(ctx, query, nodeID)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "query node coordinates", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, errs.Wrap(errs.CodeInternal, "read node coordinates", err)
		}
		return nil, errs.Wrap(errs.CodeNotFound, "node "+nodeID+" not found", errs.ErrNodeNotFound)
	}

	var node NodeCoordinates
	if err := rows.Scan(&node.NodeID, &node.Latitude, &node.Longitude, &node.ElevationM, &node.LocationName); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "scan node coordinates", err)
	}
	return &node, rows.Err()
}

// ListNodeCoordinates returns coordinates for every node in the table.
func (r *Repository) ListNodeCoordinates(ctx context.Context) ([]NodeCoordinates, error) {
	const query = `SELECT node_id, latitude, longitude, elevation_m, location_name
		FROM node_coordinates ORDER BY node_id ASC`

	rows, err := r.client.DB().QueryContext(ctx, query)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "query all node coordinates", err)
	}
	defer func() { _ = rows.Close() }()

	var nodes []NodeCoordinates
	for rows.Next() {
		var node NodeCoordinates
		if err := rows.Scan(&node.NodeID, &node.Latitude, &node.Longitude, &node.ElevationM, &node.LocationName); err != nil {
			return nil, errs.Wrap(errs.CodeInternal, "scan node coordinates", err)
		}
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "read node coordinate rows", err)
	}
	return nodes, nil
}

// DeleteNode removes the node coordinate entry along with all weather readings for the node.
func (r *Repository) DeleteNode(ctx context.Context, nodeID string) error {
	if nodeID == "" {
		return errs.ErrMissingNodeID
	}

	tx, err := r.client.DB().BeginTx(ctx, nil)
	if err != nil {
		return errs.Wrap(errs.CodeInternal, "begin transaction for node deletion", err)
	}
	defer func() { _ = tx.Rollback() }()

	statements := []string{
		`DELETE FROM weather WHERE node_id = ?;`,
		`DELETE FROM node_coordinates WHERE node_id = ?;`,
	}

	for _, stmt := range statements {
		if _, err := tx.ExecContext(ctx, stmt, nodeID); err != nil {
			return errs.Wrap(errs.CodeInternal, "delete node rows", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return errs.Wrap(errs.CodeInternal, "commit node deletion transaction", err)
	}

	if r.predictions != nil {
		r.predictions.DeleteNode(nodeID)
	}

	r.log.Debug("deleted node and associated records", zap.String("node_id", nodeID))
	return nil
}
