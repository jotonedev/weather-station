# Weather Station Docker Compose

Example deployment of the weather-station microservices using Docker Compose and a host cron script.

## Prerequisites

1. Copy `.env.example` to `.env` and replace the placeholder credentials and registry.

```bash
cp .env.example .env
```

2. Either pull prebuilt images by setting `REGISTRY` in `.env`, or build the images locally from `system/`.

```bash
cd ../..
docker build -f go/common/cmd/healthprobe/Dockerfile -t weather-station/healthprobe:latest .
docker build -f go/database/Dockerfile -t weather-station/database:latest .
docker build -f go/data-ingest/Dockerfile -t weather-station/data-ingest:latest .
docker build -f go/frontend/Dockerfile -t weather-station/frontend:latest .
docker build -f go/inference-job/Dockerfile -t weather-station/inference-job:latest .
docker build -f go/test-generator/Dockerfile -t weather-station/test-generator:latest .
docker build -f python/inference-server/Dockerfile -t weather-station/inference-server:latest .
```

When using locally built images, set `REGISTRY=weather-station` in `.env`.

## Running the Stack

```bash
# Start core services (database, data-ingest, frontend, inference-server)
docker compose up -d

# Optionally include the synthetic test-generator for local testing
docker compose --profile demo up -d

# Open the web dashboard
# http://localhost:8080 (node management at http://localhost:8080/nodes)

# Submit a test reading using your configured ingest credentials
curl -X POST http://localhost:8081/reading \
  -u node:changeme \
  -H 'Content-Type: application/json' \
  -d '{"node_id":"station-alpha","timestamp":"2026-10-20T12:00:00Z","temperature":18.5,"humidity":61.0}'

# Stop services
docker compose down

# Stop services and delete persistent volumes (database and model cache)
docker compose down -v
```

## Scheduled Forecasts with Cron

`inference-job` is a one-shot container under the `job` profile that fetches historical readings from `database`, requests 24-hour and 10-day forecasts from `inference-server`, and stores the predictions back in `database`.

Run it once on demand with the wrapper script:

```bash
chmod +x run-inference.sh
./run-inference.sh
```

The script checks that `database` and `inference-server` are running, prevents overlapping runs with `flock`, and invokes `docker compose --profile job run --rm inference-job`.

To run forecasts hourly via `crontab -e`:

```cron
0 * * * * /path/to/weather-station/system/deploy/compose/run-inference.sh >> /var/log/weather-station-inference.log 2>&1
```

Ensure the cron user has permission to talk to the Docker daemon (for example, membership in the `docker` group or running under a user systemd/rootless Docker session).
