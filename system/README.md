# Backend & Frontend for the Weather Station

Microservice backend and web dashboard for ingesting, storing, monitoring, and forecasting weather station telemetry. Services communicate internally over gRPC using the protobuf contracts in `proto/`.

## Repository Layout

```text
system/
├── deploy/
│   ├── compose/               # Example Docker Compose stack and cron script
│   └── helm/                  # Minimal example Helm chart for Kubernetes
├── go.work                    # Go workspace wiring all Go modules together
├── proto/                     # Single source of truth for .proto definitions
│   ├── buf.yaml
│   ├── buf.gen.yaml
│   ├── weather/.../*.proto    # Service contracts
│   └── gen/                   # Generated Go and Python stubs (committed)
├── go/
│   ├── common/                # Shared gRPC/HTTP server, auth, health, metrics, and DB client modules
│   ├── database/              # Embedded DuckDB storage, gRPC API, and optional PGWire server
│   ├── data-ingest/           # HTTP ingestion API and Prometheus station-health metrics
│   ├── frontend/              # Web dashboard and station node administration UI
│   ├── inference-job/         # One-shot forecast runner (CronJob / host cron)
│   └── test-generator/        # Synthetic telemetry generator for local testing
└── python/
    └── inference-server/      # Python time-series forecasting gRPC server
```

## Architecture

```mermaid
architecture-beta
    group api(cloud)[API]
    group source(cloud)[Weather Stations]

    service db(database)[Database] in api
    service inference-server(server)[Inference Server] in api
    service inference-job(server)[Inference Job] in api
    service data-ingest(server)[Data Ingest] in api
    service frontend(server)[Frontend] in api

    service weather-station(server)[Weather Station] in source
    service test-generator(server)[Test Generator] in source

    db:R -- L:inference-job
    inference-job:R -- L:inference-server
    db:T -- B:frontend
    db:L -- R:data-ingest
    weather-station:T -- B:data-ingest
    test-generator:T -- B:data-ingest
```

## Shared Conventions

- **Health and readiness probes**: Every Go service running HTTP exposes `GET /health` (liveness) and `GET /ready` (readiness). All gRPC servers (`database`, `data-ingest`, `frontend`, `inference-server`, `test-generator`) implement `grpc.health.v1` with service `""` (liveness) and `"ready"` (readiness), probed in container images via `grpc-health-probe`.
- **Listen addresses**: Go services default to `HTTP_ADDRESS=0.0.0.0:8080` and `GRPC_ADDRESS=0.0.0.0:8090`.
- **Logging**: Controlled by `GO_ENV` (production JSON logging when `GO_ENV=production`).

## Services

### `database` (Go / DuckDB)

Persistent OLAP storage service backed by embedded DuckDB.

- **Ports & APIs**:
  - gRPC `:8090` (`weather.database.v1`: `ReadingDatabaseService`, `PredictionDatabaseService`, `ReadingAggregateService`, `NodeDatabaseService`)
  - HTTP `:8080` (`/health`, `/ready`)
  - Optional read-only PostgreSQL wire protocol (`PGWIRE_ADDRESS`, disabled when unset) for BI/Grafana queries
- **Configuration**: `DUCKDB_PATH` (default `/data/weather.duckdb`), `DUCKDB_MAX_MEMORY` (`128MB`), `DUCKDB_THREADS` (`2`), `DUCKDB_CONNECT_TIMEOUT_MS` (`5000`), and optional `PGWIRE_ADDRESS`, `PGWIRE_USER` (`grafana`), `PGWIRE_PASSWORD` (required when `PGWIRE_ADDRESS` is set), `PGWIRE_QUERY_TIMEOUT` (`10s`), `PGWIRE_MAX_CONCURRENT` (`2`).

### `data-ingest` (Go)

HTTP ingestion gateway for weather readings and base-station health heartbeats, plus Prometheus metrics export. See [go/data-ingest/openapi.json](go/data-ingest/openapi.json) for request schemas.

- **HTTP Endpoints (`:8080`)**:
  - `POST /reading` (Basic Auth): Ingest a single JSON reading (`node_id`, `timestamp` / `ts`, meteorological fields, and diagnostic/health fields).
  - `POST /readings` (Basic Auth): Ingest a batch of readings as a JSON array or `{"readings": [...]}`.
  - `POST /status` (Basic Auth): Record a base-station health heartbeat (`node_id`, `boot_count`, `reset_reason`, `radio_resyncs`, `frames_invalid`, `frames_missed`, `dropped`, `buffer_dropped`, `last_http_code`).
  - `GET /metrics` (unauthenticated, keep cluster/LAN-internal): Exports Prometheus text metrics for station health and link diagnostics:
    - Base-station heartbeat gauges (`weather_station_heartbeat_*` labeled by `node_id`): `boot_count`, `reset_reason`, `radio_resyncs`, `frames_invalid`, `frames_missed`, `dropped`, `buffer_dropped`, `last_http_code`, and `received_timestamp_seconds`.
    - Control-node telemetry gauges (`weather_station_node_*` labeled by `node_id`): `reading_age_seconds` (always exported), `reset_reason`, `boot_count`, `buffer_dropped`, `pms_error_code`, CC1101 link metrics (`rx_rssi`, `rx_lqi`, `ack_rssi`, `ack_lqi`), AS5600 magnet diagnostics (`anemo_status`, `anemo_agc`, `anemo_agc_variance`, `vane_status`, `vane_agc`, `vane_agc_variance`, `rain_status`, `rain_agc`, `rain_agc_variance`), and `sensor_fault{node_id,fault}` (`aht20`, `bmp180`, `rain_calibration`, `rain_jam`, `pms_timeout`, `pms_error`, `pm_fault`). Live RF/sensor gauges are omitted once a node's latest reading is older than 15 minutes while `reading_age_seconds` remains exported.
  - `GET /health`, `GET /ready`: Liveness and readiness (verifies `database` gRPC health).
- **Configuration**: `DATABASE_ADDRESS` (default `ws-database:8090`), `HTTP_AUTH_USERNAME`, `HTTP_AUTH_PASSWORD`.

### `frontend` (Go)

Server-rendered weather dashboard and node coordinate management UI.

- **HTTP Endpoints (`:8080`)**:
  - `GET /`: Dashboard displaying latest observations, climate trends, solar arc, and hourly/daily forecasts (accepts `?node_id=<id>`).
  - `GET / POST /nodes` (Basic Auth + CSRF protected): Manage registered station coordinates (`latitude`, `longitude`, `elevation`).
  - `GET /static/`: Embedded CSS, font, and license assets with `ETag` and gzip support.
  - `GET /health`, `GET /ready`: Liveness and readiness.
- **Configuration**: `DATABASE_ADDRESS`, `DEFAULT_NODE_ID` (optional default station on `/`), `HTTP_AUTH_USERNAME`, `HTTP_AUTH_PASSWORD`.

### `inference-server` (Python)

gRPC time-series forecasting server supporting `timestral` (`mistralai/Timestral-209M`, default) and `chronos-2` (`amazon/chronos-2`). See [python/inference-server/README.md](python/inference-server/README.md) for covariate details and dependency extras.

- **Ports & APIs**: gRPC `:50051` (`weather.inference.v1.InferenceService`: `PredictHourlyWeather`, `PredictDailyWeather`, `GetModelInfo`, plus `grpc.health.v1`).
- **Configuration**: `INFERENCE_HOST` (`0.0.0.0`), `INFERENCE_PORT` (`50051`), `INFERENCE_MODEL_BACKEND` (`timestral`), `INFERENCE_MODEL_NAME` (`mistralai/Timestral-209M`), `INFERENCE_IDLE_TIMEOUT_SECONDS` (`3600.0`), `INFERENCE_MAX_WORKERS` (`4`), `INFERENCE_MAX_HORIZON_HOURS` (`240`), `INFERENCE_TIMESTRAL_SYMMETRIC_AVERAGING` (`false`), and `HF_HOME`.

### `inference-job` (Go)

One-shot batch runner intended to be triggered hourly via `cron` or a Kubernetes `CronJob`. On start it pulls historical readings from `database`, requests a 24-hour hourly forecast and a 10-day daily forecast from `inference-server`, writes the predictions back to `database`, and exits (`0` on success, `1` on failure).

- **Configuration**: `DATABASE_ADDRESS`, `INFERENCE_SERVER_ADDRESS` (default `ws-inference-server:8090`).

### `test-generator` (Go)

Optional synthetic weather simulator that periodically posts realistic readings to `data-ingest` for local development and testing without physical MCU hardware.

- **Configuration**: `INGEST_URL` (default `http://ws-data-ingest:8080/readings`), `GENERATOR_INTERVAL` (`10s`), `GENERATOR_NODE_IDS` (`station-alpha`), `HTTP_AUTH_USERNAME`, `HTTP_AUTH_PASSWORD`.

## Deployments

- **Docker Compose + Cron**: [deploy/compose/README.md](deploy/compose/README.md) (`docker-compose.yml`, `.env.example`, and `run-inference.sh` for single-host deployments).
- **Kubernetes (Helm)**: [deploy/helm/README.md](deploy/helm/README.md) (minimal example Helm chart under `deploy/helm/weather-station/`).
