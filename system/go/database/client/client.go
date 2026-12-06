package client

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	_ "github.com/duckdb/duckdb-go/v2"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

var maxMemoryPattern = regexp.MustCompile(`(?i)\A([1-9][0-9]*(\.[0-9]+)?|0\.[0-9]*[1-9][0-9]*) ?(B|KB|MB|GB|TB|PB|KIB|MIB|GIB|TIB|PIB)\z`)

// validateMaxMemory checks that v is a valid positive DuckDB memory limit (e.g. "128MB", "1.5GB")
// before interpolating it into a PRAGMA statement.
func validateMaxMemory(v string) error {
	if !maxMemoryPattern.MatchString(v) {
		return fmt.Errorf("invalid DUCKDB_MAX_MEMORY %q: expected positive size with unit (e.g. 128MB, 1GB)", v)
	}
	return nil
}

// Client wraps an embedded DuckDB database connection, provides schema management,
// and implements health.Checker for gRPC readiness probes.
type Client struct {
	db  *sql.DB
	log *zap.Logger
}

// NewClient initializes the DuckDB instance, configures PRAGMAs, and executes initial migrations.
func NewClient(lc fx.Lifecycle, cfg *Config, log *zap.Logger) (*Client, error) {
	if cfg.Path != "" && cfg.Path != ":memory:" {
		dir := filepath.Dir(cfg.Path)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("failed to create duckdb directory %q: %w", dir, err)
		}
	}

	db, err := sql.Open("duckdb", cfg.Path)
	if err != nil {
		return nil, fmt.Errorf("failed to open duckdb at %q: %w", cfg.Path, err)
	}

	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)

	c := &Client{db: db, log: log}

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			pingCtx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
			defer cancel()

			if err := db.PingContext(pingCtx); err != nil {
				c.log.Error("DuckDB ping failed", zap.Error(err))
				return err
			}

			if cfg.MaxMemory != "" {
				if err := validateMaxMemory(cfg.MaxMemory); err != nil {
					c.log.Error("Invalid DuckDB max_memory configuration", zap.String("max_memory", cfg.MaxMemory), zap.Error(err))
					return err
				}
				//nolint:gosec // G201: cfg.MaxMemory is validated by validateMaxMemory above.
				if _, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA max_memory = '%s';", cfg.MaxMemory)); err != nil {
					c.log.Warn("failed to set duckdb max_memory pragma", zap.Error(err))
				}
			}
			if cfg.Threads > 0 {
				//nolint:gosec // G201: cfg.Threads is a positive integer.
				if _, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA threads = %d;", cfg.Threads)); err != nil {
					c.log.Warn("failed to set duckdb threads pragma", zap.Error(err))
				}
			}
			if _, err := db.ExecContext(ctx, "PRAGMA wal_autocheckpoint = '1MB';"); err != nil {
				c.log.Warn("failed to set duckdb wal_autocheckpoint pragma", zap.Error(err))
			}

			if err := c.initSchema(ctx); err != nil {
				c.log.Error("DuckDB schema initialization failed", zap.Error(err))
				return fmt.Errorf("init schema: %w", err)
			}

			c.log.Info("DuckDB initialized successfully",
				zap.String("path", cfg.Path),
				zap.String("max_memory", cfg.MaxMemory),
				zap.Int("threads", cfg.Threads),
			)
			return nil
		},
		OnStop: func(_ context.Context) error {
			c.log.Info("Closing DuckDB connection")
			return db.Close()
		},
	})

	return c, nil
}

// NewTestClient creates an in-memory DuckDB client with schema initialized for testing.
func NewTestClient(ctx context.Context) (*Client, error) {
	db, err := sql.Open("duckdb", "")
	if err != nil {
		return nil, fmt.Errorf("open in-memory duckdb: %w", err)
	}

	c := &Client{db: db, log: zap.NewNop()}
	if err := c.initSchema(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return c, nil
}

// DB returns the underlying sql.DB instance.
func (c *Client) DB() *sql.DB {
	return c.db
}

// Ping checks if the database is reachable and ready to service queries.
func (c *Client) Ping(ctx context.Context) error {
	if c.db == nil {
		return fmt.Errorf("database client is nil")
	}
	return c.db.PingContext(ctx)
}

// Name implements health.Checker.
func (c *Client) Name() string {
	return "duckdb"
}

// Check implements health.Checker for readiness checking.
func (c *Client) Check(ctx context.Context) error {
	return c.Ping(ctx)
}

func (c *Client) initSchema(ctx context.Context) error {
	queries := []string{
		// 1. Weather readings table
		// TODO: This is the full schema once the migration block and primary key backfill
		// below have run once on every deployed database, at which point they can be removed.
		`CREATE TABLE IF NOT EXISTS weather (
			node_id            VARCHAR NOT NULL,
			ts                 TIMESTAMP NOT NULL,
			wind_speed         FLOAT,
			wind_angle         FLOAT,
			raw_wind_speed     FLOAT,
			raw_wind_angle     FLOAT,
			temperature        FLOAT,
			humidity           FLOAT,
			pressure           FLOAT,
			rain_1h            FLOAT,
			rain_24h           FLOAT,
			rain_rate          FLOAT,
			pm1_0              INTEGER,
			pm2_5              INTEGER,
			pm10_0             INTEGER,
			status             VARCHAR,
			PRIMARY KEY (node_id, ts)
		);`,

		// 2. Node coordinates metadata table
		`CREATE TABLE IF NOT EXISTS node_coordinates (
			node_id       VARCHAR PRIMARY KEY,
			latitude      DOUBLE NOT NULL,
			longitude     DOUBLE NOT NULL,
			elevation_m   DOUBLE NOT NULL,
			location_name VARCHAR
		);`,
	}

	for _, q := range queries {
		if _, err := c.db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("exec schema statement failed: %w (query: %s)", err, q)
		}
	}

	// Databases created before the health columns lack the composite primary key that
	// fresh databases get from CREATE TABLE. Add it idempotently so upgraded databases
	// reject duplicate (node_id, ts) rows exactly like fresh ones. DuckDB names the
	// constraint weather_node_id_ts_pkey automatically, so detect it by constraint type.
	var pkCount int
	if err := c.db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.table_constraints
		WHERE table_name = 'weather' AND constraint_type = 'PRIMARY KEY'`).Scan(&pkCount); err != nil {
		return fmt.Errorf("check weather primary key: %w", err)
	}
	if pkCount == 0 {
		if _, err := c.db.ExecContext(ctx, `ALTER TABLE weather ADD CONSTRAINT weather_pk PRIMARY KEY (node_id, ts);`); err != nil {
			return fmt.Errorf("add weather primary key: %w", err)
		}
	}

	if err := c.migrateTelemetryColumns(ctx); err != nil {
		return err
	}

	return c.initViews(ctx)
}

var droppedTelemetryColumns = []string{
	"anemo_status", "anemo_agc", "anemo_agc_variance",
	"vane_status", "vane_agc", "vane_agc_variance",
	"rain_status", "rain_agc", "rain_agc_variance",
	"health_flags", "reset_reason", "boot_count",
	"ack_rssi", "ack_lqi", "rx_rssi", "rx_lqi", "buffer_dropped",
}

func (c *Client) migrateTelemetryColumns(ctx context.Context) error {
	if _, err := c.db.ExecContext(ctx, `ALTER TABLE weather ADD COLUMN IF NOT EXISTS status VARCHAR;`); err != nil {
		return fmt.Errorf("add status column: %w", err)
	}

	var hasHealthFlags int
	if err := c.db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'weather' AND column_name = 'health_flags'`).Scan(&hasHealthFlags); err != nil {
		return fmt.Errorf("check health_flags column: %w", err)
	}
	if hasHealthFlags > 0 {
		backfill := `UPDATE weather
			SET status = CASE
				WHEN health_flags IS NULL THEN 'okay'
				WHEN (health_flags & 1) = 0 OR (health_flags & 2) = 0 OR (health_flags & 4) = 0
					OR (health_flags & 8) != 0 OR (health_flags & 16) != 0 OR (health_flags & 32) != 0
				THEN 'degraded'
				ELSE 'okay'
			END
			WHERE status IS NULL;`
		if _, err := c.db.ExecContext(ctx, backfill); err != nil {
			return fmt.Errorf("backfill weather status: %w", err)
		}
	}

	// Drop rollup views before dropping columns so DuckDB catalog dependencies do not block ALTER TABLE.
	for _, view := range []string{"weather_daily", "weather_hourly"} {
		if _, err := c.db.ExecContext(ctx, "DROP VIEW IF EXISTS "+view+";"); err != nil {
			return fmt.Errorf("drop view %s: %w", view, err)
		}
	}

	for _, col := range droppedTelemetryColumns {
		if _, err := c.db.ExecContext(ctx, "ALTER TABLE weather DROP COLUMN IF EXISTS "+col+";"); err != nil {
			return fmt.Errorf("drop telemetry column %s: %w", col, err)
		}
	}
	return nil
}

func (c *Client) initViews(ctx context.Context) error {
	// Skip view creation on minimal legacy test fixtures that lack full sensor columns.
	var hasPressure int
	if err := c.db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'weather' AND column_name = 'pressure'`).Scan(&hasPressure); err != nil {
		return fmt.Errorf("check weather columns for views: %w", err)
	}
	if hasPressure == 0 {
		return nil
	}

	views := []string{
		`CREATE OR REPLACE VIEW weather_hourly AS
		SELECT
			node_id,
			time_bucket(INTERVAL '1 hour', ts) AS bucket_start,
			avg(temperature) AS avg_temperature,
			min(temperature) AS min_temperature,
			max(temperature) AS max_temperature,
			avg(humidity) AS avg_humidity,
			min(humidity) AS min_humidity,
			max(humidity) AS max_humidity,
			avg(pressure) AS avg_pressure,
			min(pressure) AS min_pressure,
			max(pressure) AS max_pressure,
			arg_max(rain_1h, ts) FILTER (WHERE rain_1h IS NOT NULL) AS rainfall_mm,
			max(rain_rate) AS max_rain_rate,
			avg(wind_speed) AS avg_wind_speed,
			max(wind_speed) AS max_wind_speed,
			fmod(degrees(atan2(avg(sin(radians(wind_angle))), avg(cos(radians(wind_angle))))) + 360.0, 360.0) AS avg_wind_direction,
			avg(pm1_0) AS avg_pm1_0,
			avg(pm2_5) AS avg_pm2_5,
			avg(pm10_0) AS avg_pm10_0,
			count(*) AS sample_count
		FROM weather
		GROUP BY node_id, bucket_start;`,

		`CREATE OR REPLACE VIEW weather_daily AS
		WITH base AS (
			SELECT
				node_id,
				time_bucket(INTERVAL '1 day', ts) AS bucket_start,
				avg(temperature) AS avg_temperature,
				min(temperature) AS min_temperature,
				max(temperature) AS max_temperature,
				avg(humidity) AS avg_humidity,
				min(humidity) AS min_humidity,
				max(humidity) AS max_humidity,
				avg(pressure) AS avg_pressure,
				min(pressure) AS min_pressure,
				max(pressure) AS max_pressure,
				max(rain_rate) AS max_rain_rate,
				avg(wind_speed) AS avg_wind_speed,
				max(wind_speed) AS max_wind_speed,
				fmod(degrees(atan2(avg(sin(radians(wind_angle))), avg(cos(radians(wind_angle))))) + 360.0, 360.0) AS avg_wind_direction,
				avg(pm1_0) AS avg_pm1_0,
				avg(pm2_5) AS avg_pm2_5,
				avg(pm10_0) AS avg_pm10_0,
				count(*) AS sample_count
			FROM weather
			GROUP BY node_id, bucket_start
		),
		hourly_rain AS (
			SELECT
				node_id,
				time_bucket(INTERVAL '1 day', bucket_start) AS bucket_start,
				sum(rainfall_mm) AS rainfall_mm
			FROM weather_hourly
			GROUP BY node_id, time_bucket(INTERVAL '1 day', bucket_start)
		)
		SELECT
			b.node_id,
			b.bucket_start,
			b.avg_temperature, b.min_temperature, b.max_temperature,
			b.avg_humidity, b.min_humidity, b.max_humidity,
			b.avg_pressure, b.min_pressure, b.max_pressure,
			hr.rainfall_mm,
			b.max_rain_rate,
			b.avg_wind_speed, b.max_wind_speed, b.avg_wind_direction,
			b.avg_pm1_0, b.avg_pm2_5, b.avg_pm10_0,
			b.sample_count
		FROM base b
		LEFT JOIN hourly_rain hr ON b.node_id = hr.node_id AND b.bucket_start = hr.bucket_start;`,
	}

	for _, v := range views {
		if _, err := c.db.ExecContext(ctx, v); err != nil {
			return fmt.Errorf("exec view statement failed: %w", err)
		}
	}
	return nil
}
