import math

from google.protobuf.timestamp_pb2 import Timestamp
from weather.inference.v1.inference_pb2 import (
    PredictDailyWeatherRequest,
    PredictHourlyWeatherRequest,
    TimeSeriesObservation,
)

MAX_MISSING_RATIO = 0.50
HOURLY_STEP_SECONDS = 3600
DAILY_STEP_SECONDS = 10800
# Protobuf timestamps represent years 1..9999; values outside this range
# cannot convert with google.protobuf and would surface as broken requests.
MIN_TIMESTAMP_SECONDS = -62135596800
MAX_TIMESTAMP_SECONDS = 253402300799
SECONDS_PER_DAY = 86400
HOURLY_REQUIRED_FIELDS: tuple[str, ...] = ("temperature_c", "humidity_pct")
DAILY_REQUIRED_FIELDS: tuple[str, ...] = (
    "min_temperature_c",
    "max_temperature_c",
    "min_humidity_pct",
    "max_humidity_pct",
)


class ValidationError(ValueError):
    """ValidationError indicates malformed or out of bounds request data."""


# Only fields actually used by the model are validated.
SENSOR_BOUNDS = (
    ("temperature_c", -90.0, 70.0),
    ("min_temperature_c", -90.0, 70.0),
    ("max_temperature_c", -90.0, 70.0),
    ("humidity_pct", 0.0, 100.0),
    ("min_humidity_pct", 0.0, 100.0),
    ("max_humidity_pct", 0.0, 100.0),
    ("pressure_hpa", 300.0, 1100.0),
    ("min_pressure_hpa", 300.0, 1100.0),
    ("max_pressure_hpa", 300.0, 1100.0),
    ("rainfall_mm", 0.0, float("inf")),
    ("wind_speed_mps", 0.0, 150.0),
    ("wind_direction_deg", 0.0, 360.0),
    ("max_wind_speed_mps", 0.0, 150.0),
    ("wind_u_mps", -150.0, 150.0),
    ("wind_v_mps", -150.0, 150.0),
    ("max_rain_rate_mmh", 0.0, 500.0),
)


def is_effectively_missing(obs: TimeSeriesObservation, field_name: str) -> bool:
    """is_effectively_missing treats absent and non-finite sensor values as missing."""
    return not obs.HasField(field_name) or not math.isfinite(getattr(obs, field_name))


def _is_valid_suffix(
    items: list[TimeSeriesObservation],
    floored_issue_time_sec: int,
    step_seconds: int,
    required_fields: tuple[str, ...] = HOURLY_REQUIRED_FIELDS,
) -> bool:
    first_sec = items[0].timestamp.seconds
    diff = max(0, floored_issue_time_sec - first_sec)
    total_steps = max(len(items), (diff + step_seconds - 1) // step_seconds)
    if total_steps <= 0:
        return False
    for field_name in required_fields:
        missing_count = total_steps - sum(1 for item in items if not is_effectively_missing(item, field_name))
        if (missing_count / total_steps) > MAX_MISSING_RATIO:
            return False
    return True


def trim_early_outage(
    observations: list[TimeSeriesObservation],
    floored_issue_time_sec: int,
    step_seconds: int,
    required_fields: tuple[str, ...] = HOURLY_REQUIRED_FIELDS,
) -> list[TimeSeriesObservation]:
    """trim_early_outage finds the earliest suffix meeting the missing threshold across downtime gaps."""
    if not observations:
        return observations

    if _is_valid_suffix(observations, floored_issue_time_sec, step_seconds, required_fields=required_fields):
        return observations

    for start_index in range(1, len(observations)):
        gap = observations[start_index].timestamp.seconds - observations[start_index - 1].timestamp.seconds
        if gap <= step_seconds:
            continue
        suffix = observations[start_index:]
        if _is_valid_suffix(suffix, floored_issue_time_sec, step_seconds, required_fields=required_fields):
            return suffix

    return observations


def validate_observation_bounds(observation: TimeSeriesObservation, index: int) -> None:
    """validate_observation_bounds checks physical sensor boundaries for finite values."""
    for field_name, lower_bound, upper_bound in SENSOR_BOUNDS:
        if not observation.HasField(field_name):
            continue
        value = getattr(observation, field_name)
        # Non-finite values (NaN or +/-inf) are treated as missing data, not as
        # measurements: they are counted by the sparsity checks and imputed or
        # rejected there, rather than failing the whole request. Only finite
        # values are range-checked.
        if not math.isfinite(value):
            continue
        if value < lower_bound or value > upper_bound:
            raise ValidationError(f"{field_name} at index {index} out of bounds: {value}")


def _deduplicate_completed_history(
    sorted_history: list[TimeSeriesObservation],
    reference_sec: int,
    step_seconds: int,
) -> list[TimeSeriesObservation]:
    """_deduplicate_completed_history filters to completed observations and keeps the latest per UTC bucket."""
    completed = [obs for obs in sorted_history if obs.timestamp.seconds < reference_sec]
    if not completed:
        raise ValidationError("history contains no completed observations before issue_time")

    deduped_by_bucket: dict[int, TimeSeriesObservation] = {}
    for obs in completed:
        deduped_by_bucket[obs.timestamp.seconds // step_seconds] = obs
    return list(deduped_by_bucket.values())


def _validate_timestamp(label: str, timestamp: Timestamp, index: int | None = None) -> None:
    """_validate_timestamp bounds one timestamp to the protobuf representable range."""
    where = f" at index {index}" if index is not None else ""
    if timestamp.nanos < 0 or timestamp.nanos > 999_999_999:
        raise ValidationError(f"{label}{where} has invalid nanoseconds")
    if timestamp.seconds < MIN_TIMESTAMP_SECONDS or timestamp.seconds > MAX_TIMESTAMP_SECONDS:
        raise ValidationError(f"{label}{where} is out of the representable range")


def _validate_history_timestamps(request: PredictHourlyWeatherRequest | PredictDailyWeatherRequest) -> None:
    """_validate_history_timestamps bounds observation timestamps to the protobuf range."""
    for index, obs in enumerate(request.history):
        if not obs.HasField("timestamp"):
            raise ValidationError(f"observation timestamp at index {index} is missing a timestamp")
        _validate_timestamp("observation timestamp", obs.timestamp, index=index)


def _validate_forecast_end(
    request: PredictHourlyWeatherRequest | PredictDailyWeatherRequest, reference_sec: int, is_daily: bool
) -> None:
    """_validate_forecast_end rejects horizons whose last midpoint overflows the protobuf range."""
    if is_daily:
        assert isinstance(request, PredictDailyWeatherRequest)
        day_start = (reference_sec // SECONDS_PER_DAY) * SECONDS_PER_DAY
        end_sec = day_start + request.horizon_days * SECONDS_PER_DAY - DAILY_STEP_SECONDS // 2
    else:
        assert isinstance(request, PredictHourlyWeatherRequest)
        end_sec = reference_sec + request.horizon_hours * HOURLY_STEP_SECONDS + HOURLY_STEP_SECONDS // 2
    if end_sec > MAX_TIMESTAMP_SECONDS:
        raise ValidationError("forecast horizon extends beyond the representable timestamp range")


def _validate_common_request(
    request: PredictHourlyWeatherRequest | PredictDailyWeatherRequest,
    step_seconds: int = HOURLY_STEP_SECONDS,
    is_daily: bool = False,
) -> None:
    if not request.node_id or not request.node_id.strip():
        raise ValidationError("node_id is required")

    if not request.HasField("issue_time"):
        raise ValidationError("valid issue_time is required")
    _validate_timestamp("issue_time", request.issue_time)
    if request.issue_time.seconds <= 0:
        raise ValidationError("valid issue_time is required")

    _validate_history_timestamps(request)

    if len(request.history) == 0:
        raise ValidationError("history observations cannot be empty")

    sorted_history = sorted(
        request.history,
        key=lambda item: (item.timestamp.seconds, item.timestamp.nanos),
    )

    reference_sec = (request.issue_time.seconds // step_seconds) * step_seconds
    _validate_forecast_end(request, reference_sec, is_daily=is_daily)
    completed_history = _deduplicate_completed_history(sorted_history, reference_sec, step_seconds)

    required_fields = DAILY_REQUIRED_FIELDS if is_daily else HOURLY_REQUIRED_FIELDS
    retained_history = trim_early_outage(
        completed_history,
        reference_sec,
        step_seconds,
        required_fields=required_fields,
    )

    first_sec = retained_history[0].timestamp.seconds
    diff = max(0, reference_sec - first_sec)
    total_steps = max(len(retained_history), (diff + step_seconds - 1) // step_seconds)
    if total_steps <= 0:
        total_steps = len(retained_history)

    for field_name in required_fields:
        missing_count = total_steps - sum(1 for obs in retained_history if not is_effectively_missing(obs, field_name))
        if (missing_count / total_steps) > MAX_MISSING_RATIO:
            raise ValidationError(f"{field_name} exceeds maximum allowed missing ratio of 50 percent")

    for obs_index, obs in enumerate(request.history):
        validate_observation_bounds(obs, obs_index)


def validate_hourly_request(request: PredictHourlyWeatherRequest, max_horizon_hours: int = 240) -> None:
    """validate_hourly_request verifies incoming request headers, horizon, and historical observations."""
    if request.horizon_hours <= 0:
        raise ValidationError(f"horizon_hours must be positive: {request.horizon_hours}")
    if request.horizon_hours > max_horizon_hours:
        raise ValidationError(f"horizon_hours exceeds maximum allowed of {max_horizon_hours}: {request.horizon_hours}")
    _validate_common_request(request, step_seconds=HOURLY_STEP_SECONDS, is_daily=False)


def validate_daily_request(request: PredictDailyWeatherRequest) -> None:
    """validate_daily_request verifies incoming request headers, horizon, and historical observations."""
    if request.horizon_days <= 0:
        raise ValidationError(f"horizon_days must be positive: {request.horizon_days}")
    if request.horizon_days > 30:
        raise ValidationError(f"horizon_days exceeds maximum allowed of 30: {request.horizon_days}")
    _validate_common_request(request, step_seconds=DAILY_STEP_SECONDS, is_daily=True)
