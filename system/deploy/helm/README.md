# Weather Station Helm Chart (Example)

Minimal Kubernetes Helm chart for running the core weather-station microservices (`database`, `data-ingest`, `frontend`, `inference-server`, and the hourly `inference-job` CronJob).

## Included Components

- **Deployments and Services**: `database` (with `ReadWriteOnce` PVC), `data-ingest`, `frontend`, and `inference-server` (with HuggingFace cache PVC)
- **Scheduled Forecasting**: `inference-job` `CronJob` running hourly with `concurrencyPolicy: Forbid`
- **Optional Ingress**: Disabled by default; when enabled, routes `/reading`, `/readings`, and `/status` to `data-ingest` and `/` to `frontend` while keeping `/metrics` cluster-internal

This example intentionally omits cluster-specific storage classes, node placement, NetworkPolicies, and monitoring stack add-ons.

## Usage

Create a Kubernetes Secret for Basic Auth instead of keeping inline passwords in `values.yaml`:

```bash
kubectl create secret generic weather-station-auth \
  --from-literal=data-ingest-username=node \
  --from-literal=data-ingest-password='<ingest-password>' \
  --from-literal=frontend-username=admin \
  --from-literal=frontend-password='<frontend-password>'
```

Lint, render, and install with your container registry prefix:

```bash
helm lint --strict ./weather-station
helm template weather-station ./weather-station

helm upgrade --install weather-station ./weather-station \
  --set database.image.repository=ghcr.io/your-org/database \
  --set dataIngest.image.repository=ghcr.io/your-org/data-ingest \
  --set frontend.image.repository=ghcr.io/your-org/frontend \
  --set inferenceServer.image.repository=ghcr.io/your-org/inference-server \
  --set inferenceJob.image.repository=ghcr.io/your-org/inference-job \
  --set dataIngest.auth.existingSecret.name=weather-station-auth \
  --set frontend.auth.existingSecret.name=weather-station-auth
```

Trigger a manual forecast run outside the hourly schedule:

```bash
kubectl create job --from=cronjob/weather-station-inference-job manual-forecast
```
