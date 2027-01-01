# Another Weather Station - Oasi

Weather station with 3D-printed sensor enclosures, and long range transmissions over a 433 MHz radio link, and a microservice backend for storage, forecasting, and visualization.

I wanted to design a personal weather station to do weather observations and generate forecasts while also experimenting with microservices using [gRPC](https://grpc.io/) and [Uber Fx](https://uber-go.github.io/fx/).

![Weather station web dashboard](pictures/web-interface/homepage-01-darkmode-desktop.webp)

## Structure

- [`3dmodels/`](3dmodels/) contains 3MF models and bills of materials for the Stevenson screen air box, anemometer and wind vane assembly, and tipping-bucket rain gauge
- [`mcu/`](mcu/) contains PlatformIO ESP32-S3 firmware for the sensor mast `control-node` and indoor `base-station`
- [`pictures/`](pictures/) contains build photos and a web dashboard screenshot
- [`system/`](system/) contains the Go and Python microservices, protobuf contracts, and a [Docker Compose deployment](system/deploy/compose/README.md) with a host cron script

## Overview

```mermaid
flowchart LR
    subgraph Enclosures["3dmodels/"]
        AirBox["Air Sensor Box (AHT20, BMP180, PMS7003)"]
        Wind["Anemometer and Wind Vane (2x AS5600)"]
        Rain["Rain Gauge (AS5600)"]
    end

    subgraph Firmware["mcu/"]
        CN["Control Node (ESP32-S3)"]
        BS["Base Station (LOLIN S3 Mini)"]
    end

    subgraph Backend["system/"]
        Ingest["data-ingest (Go)"]
        DB[("database (Go / DuckDB)")]
        Job["inference-job (Go CronJob)"]
        Inf["inference-server (Python)"]
        FE["frontend (Go)"]
    end

    AirBox -->|SoftI2C / UART| CN
    Wind -->|I2C / SoftI2C| CN
    Rain -->|I2C| CN

    CN -->|433 MHz CC1101 ARQ| BS
    BS -->|HTTP POST /readings| Ingest

    Ingest -->|gRPC| DB
    FE -->|gRPC| DB
    Job -->|gRPC| DB
    Job -->|gRPC| Inf
```

## Quick Start

### Backend (Docker Compose and Cron)

See [system/deploy/compose/README.md](system/deploy/compose/README.md) for image build commands, environment configuration, and cron setup.

```bash
cd system/deploy/compose
cp .env.example .env
docker compose up -d
```

- Dashboard runs on `http://localhost:8080` (`http://localhost:8080/nodes` for station management)
- Ingestion HTTP API listens on `http://localhost:8081` (`POST /reading`, `POST /readings`, `POST /status`)
- Run synthetic telemetry locally with `docker compose --profile demo up -d`
- Trigger 24-hour and 10-day forecasts on demand or via hourly `cron` with `./run-inference.sh`

### Firmware (PlatformIO)

See [mcu/README.md](mcu/README.md) for wiring, radio protocol details, and configuration.

1. Create `mcu/src/base-station/secrets.h` (gitignored) to override `WIFI_SSID`, `WIFI_PASSWORD`, `INGEST_BASE_URL`, `INGEST_HTTPS`, `INGEST_AUTH_USER`, and `INGEST_AUTH_PASSWORD` from [config.h](mcu/src/base-station/config.h)
2. Create `mcu/src/base-station/ca_cert.h` (gitignored) if using `INGEST_HTTPS 1` with a private CA
3. Build and flash from `mcu/`

```bash
pio run -e control-node -e base-station
pio run -t upload -e control-node
pio run -t upload -e base-station
```

### Enclosures (3D Models)

See [3dmodels/README.md](3dmodels/README.md) for the parts list, calibration notes, and links to each sensor housing project.
