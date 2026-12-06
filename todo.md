# TODO

## Why frontend exports the same station metrics as database

Both microservices independently export per-node station health gauges
from the latest reading in DuckDB.

- `system/go/database/handler/metrics` reads the timestorage repository directly
- `system/go/frontend/handler/metrics` re-fetches the same readings over gRPC

The database service is authoritative. It exports reset_reason, which the
brownout alert rule needs, and clamps reading_age to zero. The frontend
exports the same gauges minus reset_reason and without the clamp. The
scraped values match in steady state and can diverge during a scrape.

Dashboards filter to service="database" to avoid doubled series. The
frontend copy stays as a cross-check for the database value.

## Investigate option 1 for weather values in Grafana

Option 1 exports the latest readings as Prometheus gauges from the
database metrics handler. Grafana charts them through VictoriaMetrics.
This is the recommended option compared to Quack or a Postgres-wire
server, which need a Grafana client that does not exist yet.

Investigation questions

- Confirm the metric names and units Grafana can format. The candidates
  are temperature, humidity, pressure, wind_speed, wind_angle, rain_1h,
  rain_24h, rain_rate, and rain_status
- Confirm the gauges carry node_id like the existing station health gauges
- Confirm the gauge values match the readings stored in DuckDB
- Confirm the 15s scrape and the 1 month retention cover the 7 day
  dashboard range
- Confirm the added gauges do not double series per service
- Update the dashboards in grafana-provisioning-weather-station once the
  gauges exist

Next steps once the investigation answers the questions

- Extend `database/handler/metrics` with the weather gauges, keeping the
  existing style and naming
- Run gofmt, go vet, and -race tests before committing
- Restart the database service and verify the new metrics in
  VictoriaMetrics

## Alerts reference heartbeat metrics without data

The provisioned alert rules query weather_station_heartbeat_* metrics from
data-ingest. No heartbeat series exist in VictoriaMetrics today, so those
rules cannot fire. Check whether the data-ingest heartbeat store receives
heartbeats from the station or whether the feature is off.
