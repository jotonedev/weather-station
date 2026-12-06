package pgwire

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	duckdb "weather-station/database/client"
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

func startTestServer(t *testing.T) (*duckdb.Client, string, func()) {
	t.Helper()
	ctx := context.Background()

	dbClient, err := duckdb.NewTestClient(ctx)
	if err != nil {
		t.Fatalf("NewTestClient: %v", err)
	}

	lc := &testLifecycle{}
	cfg := &Config{
		Address:       "127.0.0.1:0",
		Username:      "grafana",
		Password:      "secret-pass",
		QueryTimeout:  5 * time.Second,
		MaxConcurrent: 2,
	}

	srv, err := NewServer(lc, cfg, dbClient, zap.NewNop())
	if err != nil {
		_ = dbClient.DB().Close()
		t.Fatalf("NewServer: %v", err)
	}
	if err := lc.start(ctx); err != nil {
		_ = dbClient.DB().Close()
		t.Fatalf("lifecycle start: %v", err)
	}

	cleanup := func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = lc.stop(stopCtx)
		_ = dbClient.DB().Close()
	}
	return dbClient, srv.Addr(), cleanup
}

func TestNewConfig_RequiresPasswordWhenEnabled(t *testing.T) {
	t.Setenv("PGWIRE_ADDRESS", "127.0.0.1:5432")
	t.Setenv("PGWIRE_PASSWORD", "")

	if _, err := NewConfig(); err == nil {
		t.Fatal("expected error when PGWIRE_ADDRESS is set without PGWIRE_PASSWORD")
	}
}

func TestPgWire_AuthAndQueries(t *testing.T) {
	ctx := context.Background()
	dbClient, addr, cleanup := startTestServer(t)
	defer cleanup()

	_, err := dbClient.DB().ExecContext(ctx, `
		INSERT INTO node_coordinates (node_id, latitude, longitude, elevation_m, location_name)
		VALUES ('station-1', 48.1, 17.1, 150.0, 'Garden');
		INSERT INTO weather (node_id, ts, temperature, humidity, pressure, rain_1h, pm2_5)
		VALUES
			('station-1', TIMESTAMP '2026-12-06 10:15:00', 11.5, 55.0, 1012.3, 1.2, 8),
			('station-1', TIMESTAMP '2026-12-06 10:45:00', 13.5, NULL, 1013.3, 2.0, 10);
	`)
	if err != nil {
		t.Fatalf("seed test data: %v", err)
	}

	t.Run("rejects invalid password", func(t *testing.T) {
		dsn := fmt.Sprintf("postgres://grafana:wrong-pass@%s/weather?sslmode=disable", addr)
		conn, err := pgx.Connect(ctx, dsn)
		if err == nil {
			_ = conn.Close(ctx)
			t.Fatal("expected authentication failure for wrong password")
		}
	})

	dsn := fmt.Sprintf("postgres://grafana:secret-pass@%s/weather?sslmode=disable", addr)
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	t.Run("queries raw weather with parameter and NULL", func(t *testing.T) {
		var temp float32
		var humidity *float32
		var pm25 int32
		var ts time.Time
		err := conn.QueryRow(ctx, `
			SELECT ts, temperature, humidity, pm2_5
			FROM weather
			WHERE node_id = $1
			ORDER BY ts DESC
			LIMIT 1
		`, "station-1").Scan(&ts, &temp, &humidity, &pm25)
		if err != nil {
			t.Fatalf("query weather: %v", err)
		}
		if temp != 13.5 || humidity != nil || pm25 != 10 {
			t.Fatalf("unexpected row: temp=%v humidity=%v pm25=%d", temp, humidity, pm25)
		}
	})

	t.Run("queries rollup views", func(t *testing.T) {
		var avgTemp, rainfall float64
		var samples int64
		err := conn.QueryRow(ctx, `
			SELECT avg_temperature, rainfall_mm, sample_count
			FROM weather_hourly
			WHERE node_id = 'station-1'
		`).Scan(&avgTemp, &rainfall, &samples)
		if err != nil {
			t.Fatalf("query weather_hourly: %v", err)
		}
		if avgTemp != 12.5 || rainfall != 2.0 || samples != 2 {
			t.Fatalf("unexpected hourly rollup: avgTemp=%v rainfall=%v samples=%d", avgTemp, rainfall, samples)
		}

		err = conn.QueryRow(ctx, `
			SELECT avg_temperature, rainfall_mm, sample_count
			FROM weather_daily
			WHERE node_id = 'station-1'
		`).Scan(&avgTemp, &rainfall, &samples)
		if err != nil {
			t.Fatalf("query weather_daily: %v", err)
		}
		if avgTemp != 12.5 || rainfall != 2.0 || samples != 2 {
			t.Fatalf("unexpected daily rollup: avgTemp=%v rainfall=%v samples=%d", avgTemp, rainfall, samples)
		}
	})

	t.Run("handles session no-op commands", func(t *testing.T) {
		if _, err := conn.Exec(ctx, `SET TimeZone = 'UTC'`); err != nil {
			t.Fatalf("SET TimeZone: %v", err)
		}
	})

	t.Run("rejects write and multi-statement queries", func(t *testing.T) {
		blocked := []string{
			"INSERT INTO node_coordinates VALUES ('x', 1, 1, 1, 'x')",
			"DROP TABLE weather",
			"PRAGMA version",
			"ATTACH '/tmp/x.db' AS x",
			"SELECT 1; DROP TABLE weather",
		}
		for _, q := range blocked {
			if _, err := conn.Exec(ctx, q); err == nil {
				t.Fatalf("expected query %q to be rejected, but it succeeded", q)
			}
		}
	})
}
