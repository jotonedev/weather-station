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

## Add weather values to Grafana

Weather sensor values live in DuckDB readings and are not exported as
Prometheus metrics. Extend `database/handler/metrics` to export gauges for
the weather fields on timestorage.Reading. The fields are temperature,
humidity, pressure, wind_speed, wind_angle, rain_1h, rain_24h, rain_rate,
and rain_status. VictoriaMetrics picks them up from the existing /metrics
scrape on the database service. Then add a Weather dashboard with panels
for the new metrics.

## Alerts reference heartbeat metrics without data

The provisioned alert rules query weather_station_heartbeat_* metrics from
data-ingest. No heartbeat series exist in VictoriaMetrics today, so those
rules cannot fire. Check whether the data-ingest heartbeat store receives
heartbeats from the station or whether the feature is off.
