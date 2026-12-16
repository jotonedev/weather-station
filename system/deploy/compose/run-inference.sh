#!/usr/bin/env bash
# Run the one-shot weather forecast job via Docker Compose.
# Intended for host cron or systemd timers, for example hourly:
#   0 * * * * /path/to/weather-station/system/deploy/compose/run-inference.sh >> /var/log/weather-station-inference.log 2>&1

set -euo pipefail

export PATH="/usr/local/bin:/usr/bin:/bin:${PATH:-}"

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
LOCK_FILE="${LOCK_FILE:-/tmp/weather-station-inference.lock}"

log() {
  printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"
}

if ! command -v docker >/dev/null 2>&1; then
  log "ERROR: docker command not found in PATH" >&2
  exit 1
fi

if command -v flock >/dev/null 2>&1; then
  exec 9>"${LOCK_FILE}"
  if ! flock -n 9; then
    log "SKIP: inference-job is already running"
    exit 0
  fi
fi

cd "${SCRIPT_DIR}"

running_services="$(docker compose ps --services --status running 2>/dev/null || true)"
for required in database inference-server; do
  if ! printf '%s\n' "${running_services}" | grep -qx "${required}"; then
    log "ERROR: required service '${required}' is not running; start the stack with 'docker compose up -d' first" >&2
    exit 1
  fi
done

log "START: running inference-job"
docker compose --profile job run --rm inference-job
log "DONE: inference-job completed"
