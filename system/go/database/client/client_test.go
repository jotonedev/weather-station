package client

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"
)

type testLifecycle struct {
	hooks []fx.Hook
}

func (l *testLifecycle) Append(hook fx.Hook) {
	l.hooks = append(l.hooks, hook)
}

func (l *testLifecycle) start(ctx context.Context) error {
	for _, hook := range l.hooks {
		if hook.OnStart != nil {
			if err := hook.OnStart(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *testLifecycle) stop(ctx context.Context) error {
	for i := len(l.hooks) - 1; i >= 0; i-- {
		if l.hooks[i].OnStop != nil {
			if err := l.hooks[i].OnStop(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func countTable(t *testing.T, db *sql.DB, tableName string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM duckdb_tables() WHERE table_name = ?`, tableName).Scan(&count); err != nil {
		t.Fatalf("query duckdb_tables for %q: %v", tableName, err)
	}
	return count
}

func countIndex(t *testing.T, db *sql.DB, indexName string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM duckdb_indexes() WHERE index_name = ?`, indexName).Scan(&count); err != nil {
		t.Fatalf("query duckdb_indexes for %q: %v", indexName, err)
	}
	return count
}

func TestNewClient_WalAutocheckpoint(t *testing.T) {
	ctx := context.Background()

	refDB, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatalf("open reference duckdb: %v", err)
	}
	defer func() { _ = refDB.Close() }()

	var defaultSetting string
	if err := refDB.QueryRowContext(ctx, `SELECT current_setting('wal_autocheckpoint')`).Scan(&defaultSetting); err != nil {
		t.Fatalf("query default wal_autocheckpoint: %v", err)
	}
	if _, err := refDB.ExecContext(ctx, `PRAGMA wal_autocheckpoint = '1MB';`); err != nil {
		t.Fatalf("set reference wal_autocheckpoint: %v", err)
	}
	var expectedSetting string
	if err := refDB.QueryRowContext(ctx, `SELECT current_setting('wal_autocheckpoint')`).Scan(&expectedSetting); err != nil {
		t.Fatalf("query expected wal_autocheckpoint: %v", err)
	}
	if expectedSetting == defaultSetting {
		t.Fatalf("expected wal_autocheckpoint to differ from default %q", defaultSetting)
	}

	lc := &testLifecycle{}
	cfg := &Config{
		Path:           filepath.Join(t.TempDir(), "weather.duckdb"),
		MaxMemory:      "128MB",
		Threads:        2,
		ConnectTimeout: 5 * time.Second,
	}

	client, err := NewClient(lc, cfg, zap.NewNop())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if err := lc.start(ctx); err != nil {
		t.Fatalf("lifecycle start: %v", err)
	}
	defer func() {
		if err := lc.stop(ctx); err != nil {
			t.Fatalf("lifecycle stop: %v", err)
		}
	}()

	var gotSetting string
	if err := client.DB().QueryRowContext(ctx, `SELECT current_setting('wal_autocheckpoint')`).Scan(&gotSetting); err != nil {
		t.Fatalf("query client wal_autocheckpoint: %v", err)
	}
	if gotSetting != expectedSetting {
		t.Fatalf("wal_autocheckpoint = %q, want %q", gotSetting, expectedSetting)
	}
}

func TestInitSchema_FreshDatabase(t *testing.T) {
	ctx := context.Background()
	client, err := NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()

	for _, table := range []string{"weather", "node_coordinates"} {
		if count := countTable(t, client.DB(), table); count != 1 {
			t.Errorf("expected table %q to exist, count = %d", table, count)
		}
	}
	for _, table := range []string{"hourly_predictions", "daily_predictions"} {
		if count := countTable(t, client.DB(), table); count != 0 {
			t.Errorf("expected legacy table %q to be absent, count = %d", table, count)
		}
	}
	for _, idx := range []string{"idx_weather_node_ts", "idx_hourly_predictions_node_ts", "idx_daily_predictions_node_ts"} {
		if count := countIndex(t, client.DB(), idx); count != 0 {
			t.Errorf("expected index %q to be absent, count = %d", idx, count)
		}
	}
}

var healthColumns = []string{
	"health_flags", "reset_reason", "boot_count",
	"ack_rssi", "ack_lqi", "rx_rssi", "rx_lqi", "buffer_dropped",
}

func countWeatherColumn(t *testing.T, db *sql.DB, columnName string) int {
	t.Helper()
	var count int
	query := `SELECT count(*) FROM duckdb_columns() WHERE table_name = 'weather' AND column_name = ?`
	if err := db.QueryRow(query, columnName).Scan(&count); err != nil {
		t.Fatalf("query duckdb_columns for %q: %v", columnName, err)
	}
	return count
}

func countPrimaryKey(t *testing.T, db *sql.DB) int {
	t.Helper()
	var count int
	query := `SELECT count(*) FROM duckdb_constraints() WHERE table_name = 'weather' AND constraint_type = 'PRIMARY KEY'`
	if err := db.QueryRow(query).Scan(&count); err != nil {
		t.Fatalf("query duckdb_constraints for weather primary key: %v", err)
	}
	return count
}

func TestInitSchemaHealthColumnsAndPrimaryKey(t *testing.T) {
	ctx := context.Background()
	client, err := NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = client.DB().Close() }()

	for _, column := range healthColumns {
		if count := countWeatherColumn(t, client.DB(), column); count != 0 {
			t.Errorf("expected telemetry column %q to be absent, count = %d", column, count)
		}
	}
	if count := countWeatherColumn(t, client.DB(), "status"); count != 1 {
		t.Errorf("expected status column to exist, count = %d", count)
	}
	if count := countPrimaryKey(t, client.DB()); count != 1 {
		t.Errorf("expected weather primary key, count = %d", count)
	}

	// Running the migrations again must be a no-op for existing databases.
	if err := client.initSchema(ctx); err != nil {
		t.Fatalf("second initSchema: %v", err)
	}
}

func TestInitSchemaAddsHealthColumnsToExistingTableAndPrimaryKey(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatalf("open in-memory duckdb: %v", err)
	}
	defer func() { _ = db.Close() }()

	// A database created before the health columns existed.
	schema := `CREATE TABLE weather (
		node_id       VARCHAR NOT NULL,
		ts            TIMESTAMP NOT NULL,
		temperature   FLOAT,
		humidity      FLOAT
	);`
	if _, err := db.ExecContext(ctx, schema); err != nil {
		t.Fatalf("create legacy weather table: %v", err)
	}

	client := &Client{db: db, log: zap.NewNop()}
	if err := client.initSchema(ctx); err != nil {
		t.Fatalf("initSchema on legacy table: %v", err)
	}

	if count := countWeatherColumn(t, db, "status"); count != 0 {
		t.Errorf("expected minimal legacy table without status column to stay unchanged, count = %d", count)
	}
	if count := countPrimaryKey(t, db); count != 1 {
		t.Errorf("expected migrated weather primary key, count = %d", count)
	}

	// Running initSchema again must be a no-op for the primary key as well.
	if err := client.initSchema(ctx); err != nil {
		t.Fatalf("second initSchema on legacy table: %v", err)
	}
}

func TestInitSchemaPrimaryKeySkipsDuplicatesOnUpgradedTable(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatalf("open in-memory duckdb: %v", err)
	}
	defer func() { _ = db.Close() }()

	// A database created before the primary key existed.
	schema := `CREATE TABLE weather (
		node_id       VARCHAR NOT NULL,
		ts            TIMESTAMP NOT NULL,
		temperature   FLOAT
	);`
	if _, err := db.ExecContext(ctx, schema); err != nil {
		t.Fatalf("create legacy weather table: %v", err)
	}

	client := &Client{db: db, log: zap.NewNop()}
	if err := client.initSchema(ctx); err != nil {
		t.Fatalf("initSchema on legacy table: %v", err)
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO weather (node_id, ts, temperature) VALUES ('n1', '2026-01-01 00:00:00', 10.0)`); err != nil {
		t.Fatalf("insert first reading: %v", err)
	}
	res, err := db.ExecContext(ctx, `INSERT INTO weather (node_id, ts, temperature) VALUES ('n1', '2026-01-01 00:00:00', 20.0), ('n1', '2026-01-02 00:00:00', 30.0) ON CONFLICT DO NOTHING`)
	if err != nil {
		t.Fatalf("insert duplicate with ON CONFLICT DO NOTHING: %v", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		t.Fatalf("RowsAffected: %v", err)
	}
	if affected != 1 {
		t.Errorf("RowsAffected = %d, want 1 (duplicate skipped)", affected)
	}

	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM weather`).Scan(&count); err != nil {
		t.Fatalf("count weather rows: %v", err)
	}
	if count != 2 {
		t.Errorf("weather rows = %d, want 2 (legacy duplicate must be skipped)", count)
	}
}

func TestValidateMaxMemory(t *testing.T) {
	valid := []string{
		"128MB",
		"256mb",
		"1GB",
		"1.5GB",
		"0.5GiB",
		"512 MiB",
		"1024B",
		"2TB",
		"64KiB",
		"1PB",
		"1PiB",
	}
	for _, v := range valid {
		if err := validateMaxMemory(v); err != nil {
			t.Errorf("validateMaxMemory(%q) unexpected error: %v", v, err)
		}
	}

	invalid := []string{
		"",
		"128",
		"MB",
		"0MB",
		"0.0GB",
		"-128MB",
		"128XB",
		" 128MB",
		"128MB ",
		"128  MB",
		"128MB\n",
		"128MB'",
		"128MB'; DROP TABLE weather; --",
	}
	for _, v := range invalid {
		if err := validateMaxMemory(v); err == nil {
			t.Errorf("validateMaxMemory(%q) expected error, got nil", v)
		}
	}
}

func TestNewClient_MaxMemoryValidation(t *testing.T) {
	ctx := context.Background()

	t.Run("rejects invalid max_memory before PRAGMA", func(t *testing.T) {
		lc := &testLifecycle{}
		cfg := &Config{
			Path:           ":memory:",
			MaxMemory:      "128MB'; DROP TABLE weather; --",
			Threads:        2,
			ConnectTimeout: 5 * time.Second,
		}
		client, err := NewClient(lc, cfg, zap.NewNop())
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		defer func() { _ = client.DB().Close() }()

		if err := lc.start(ctx); err == nil {
			t.Fatal("expected lifecycle start to fail for invalid max_memory, got nil")
		}
	})

	t.Run("accepts valid max_memory", func(t *testing.T) {
		lc := &testLifecycle{}
		cfg := &Config{
			Path:           ":memory:",
			MaxMemory:      "256MB",
			Threads:        2,
			ConnectTimeout: 5 * time.Second,
		}
		client, err := NewClient(lc, cfg, zap.NewNop())
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		if err := lc.start(ctx); err != nil {
			t.Fatalf("lifecycle start: %v", err)
		}
		defer func() {
			if err := lc.stop(ctx); err != nil {
				t.Fatalf("lifecycle stop: %v", err)
			}
		}()

		var gotMemory string
		if err := client.DB().QueryRowContext(ctx, `SELECT current_setting('max_memory')`).Scan(&gotMemory); err != nil {
			t.Fatalf("query max_memory: %v", err)
		}
		if gotMemory == "" {
			t.Fatal("expected non-empty max_memory setting")
		}
	})
}

func TestRollupViews(t *testing.T) {
	ctx := context.Background()
	c, err := NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}
	defer func() { _ = c.DB().Close() }()

	_, err = c.DB().ExecContext(ctx, `
		INSERT INTO weather (node_id, ts, temperature, humidity, pressure, rain_1h, rain_rate, wind_speed, wind_angle, pm1_0, pm2_5, pm10_0)
		VALUES
			('node-a', TIMESTAMP '2026-12-06 10:15:00', 10.0, 50.0, 1010.0, 1.2, 2.0, 3.0, 90.0, 5, 10, 15),
			('node-a', TIMESTAMP '2026-12-06 10:45:00', 12.0, 60.0, 1012.0, 2.5, 4.0, 5.0, 90.0, 7, 14, 21),
			('node-a', TIMESTAMP '2026-12-06 11:30:00', 14.0, 70.0, 1014.0, 1.5, 3.0, 4.0, 90.0, 6, 12, 18);
	`)
	if err != nil {
		t.Fatalf("insert test weather rows: %v", err)
	}

	var hourlyCount int
	var avgTemp, rainfall float64
	if err := c.DB().QueryRowContext(ctx, `
		SELECT sample_count, avg_temperature, rainfall_mm
		FROM weather_hourly
		WHERE node_id = 'node-a' AND bucket_start = TIMESTAMP '2026-12-06 10:00:00'
	`).Scan(&hourlyCount, &avgTemp, &rainfall); err != nil {
		t.Fatalf("query weather_hourly: %v", err)
	}
	if hourlyCount != 2 || avgTemp != 11.0 || rainfall != 2.5 {
		t.Fatalf("unexpected weather_hourly row: count=%d avgTemp=%v rainfall=%v", hourlyCount, avgTemp, rainfall)
	}

	var dailyCount int
	var dailyTemp, dailyRain float64
	if err := c.DB().QueryRowContext(ctx, `
		SELECT sample_count, avg_temperature, rainfall_mm
		FROM weather_daily
		WHERE node_id = 'node-a' AND bucket_start = TIMESTAMP '2026-12-06 00:00:00'
	`).Scan(&dailyCount, &dailyTemp, &dailyRain); err != nil {
		t.Fatalf("query weather_daily: %v", err)
	}
	if dailyCount != 3 || dailyTemp != 12.0 || dailyRain != 4.0 {
		t.Fatalf("unexpected weather_daily row: count=%d avgTemp=%v dailyRain=%v", dailyCount, dailyTemp, dailyRain)
	}
}
