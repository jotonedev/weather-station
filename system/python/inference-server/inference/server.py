import logging
import threading
from concurrent import futures
from datetime import UTC, datetime, timedelta

import grpc
from google.protobuf.timestamp_pb2 import Timestamp
from grpc_health.v1 import health, health_pb2, health_pb2_grpc
from weather.inference.v1 import inference_pb2, inference_pb2_grpc

from inference.backends import create_backend
from inference.backends.base import ForecastBackend
from inference.config import Config
from inference.covariates import prepare_context_and_covariates
from inference.features import (
    DAILY_BUCKET_STEP,
    DAILY_BUCKETS_PER_DAY,
    compute_daily_substep_plan,
    extract_observation_dataframe,
    floor_to_hour,
    generate_hourly_future_timestamps,
    generate_step_future_timestamps,
    sort_observations,
)
from inference.formatter import format_daily_predictions, format_hourly_predictions
from inference.solar import hourly_known_covariates
from inference.validator import (
    ValidationError,
    validate_daily_request,
    validate_hourly_request,
)

logger = logging.getLogger(__name__)


def _extract_location(
    request: inference_pb2.PredictHourlyWeatherRequest | inference_pb2.PredictDailyWeatherRequest,
) -> tuple[float | None, float | None, float | None]:
    """_extract_location extracts optional latitude, longitude, and elevation_m from a request."""
    lat = request.latitude if request.HasField("latitude") else None
    lon = request.longitude if request.HasField("longitude") else None
    elev = request.elevation_m if request.HasField("elevation_m") else None
    return lat, lon, elev


class InferenceServicer(inference_pb2_grpc.InferenceServiceServicer):
    """InferenceServicer handles weather forecasting and model metadata gRPC requests."""

    def __init__(self, backend: ForecastBackend, config: Config):
        """InferenceServicer stores the forecast backend and configuration."""
        self.backend = backend
        self.config = config

    def _warn_if_horizon_exceeds_cap(self, prediction_length: int) -> None:
        max_recommended = self.backend.max_recommended_horizon()
        if max_recommended is not None and prediction_length > max_recommended:
            logger.warning(
                "prediction length %d exceeds the recommended maximum of %d for model %s; "
                "longer forecasts may degrade in quality",
                prediction_length,
                max_recommended,
                self.backend.model_name,
            )

    def _fail_internal(
        self, context: grpc.ServicerContext, rpc: str, node_id: str, horizon: int, err: Exception
    ) -> None:
        """_fail_internal maps an unexpected failure to INTERNAL and logs it with request context."""
        logger.exception("inference failed rpc=%s node=%s horizon=%s", rpc, node_id, horizon)
        context.set_code(grpc.StatusCode.INTERNAL)
        context.set_details(f"inference failed: {err}")

    def _fail_validation(self, context: grpc.ServicerContext, err: ValidationError) -> None:
        """_fail_validation maps a request validation failure to INVALID_ARGUMENT."""
        context.set_code(grpc.StatusCode.INVALID_ARGUMENT)
        context.set_details(str(err))

    def PredictHourlyWeather(
        self,
        request: inference_pb2.PredictHourlyWeatherRequest,
        context: grpc.ServicerContext,
    ) -> inference_pb2.PredictHourlyWeatherResponse:
        """PredictHourlyWeather runs ingress validation, feature transformations, and hourly forecasting."""
        try:
            validate_hourly_request(request, max_horizon_hours=self.config.max_horizon_hours)

            prediction_length = request.horizon_hours
            issue_time_dt = floor_to_hour(request.issue_time.ToDatetime().replace(tzinfo=UTC))
            aligned_issue_time = Timestamp()
            aligned_issue_time.FromDatetime(issue_time_dt)

            sorted_observations = sort_observations(request.history)
            observation_df = extract_observation_dataframe(
                sorted_observations,
                step=timedelta(hours=1),
                issue_time=issue_time_dt,
            )

            prepared = prepare_context_and_covariates(observation_df, is_daily=False)
            past_timestamps = observation_df["timestamp"].tolist()
            future_timestamps = generate_hourly_future_timestamps(issue_time_dt, prediction_length)
            lat, lon, elev = _extract_location(request)

            known_past = hourly_known_covariates(past_timestamps, latitude=lat, longitude=lon, elevation_m=elev)
            known_future = hourly_known_covariates(future_timestamps, latitude=lat, longitude=lon, elevation_m=elev)
            past_covariates = {**prepared.past_covariates, **known_past}

            logger.info(
                "hourly forecast node=%s context_steps=%d horizon=%d targets=%s past_covariates=%s known_covariates=%s",
                request.node_id,
                len(past_timestamps),
                prediction_length,
                prepared.target_columns,
                list(prepared.past_covariates.keys()),
                list(known_future.keys()),
            )
            self._warn_if_horizon_exceeds_cap(prediction_length)

            quantiles, quantile_levels = self.backend.predict(
                target=prepared.target,
                past_covariates=past_covariates,
                future_covariates=known_future,
                prediction_length=prediction_length,
            )

            predictions = format_hourly_predictions(
                node_id=request.node_id,
                issue_time=aligned_issue_time,
                horizon_hours=prediction_length,
                quantiles=quantiles,
                target_columns=prepared.target_columns,
                quantile_levels=quantile_levels,
            )

            now = datetime.now(UTC)
            computed_at = Timestamp()
            computed_at.FromDatetime(now)
        except ValidationError as validation_err:
            self._fail_validation(context, validation_err)
            return inference_pb2.PredictHourlyWeatherResponse()
        except Exception as inference_err:  # noqa: BLE001 - gRPC boundary must map any failure to INTERNAL
            self._fail_internal(context, "PredictHourlyWeather", request.node_id, request.horizon_hours, inference_err)
            return inference_pb2.PredictHourlyWeatherResponse()

        return inference_pb2.PredictHourlyWeatherResponse(
            predictions=predictions,
            computed_at=computed_at,
        )

    def PredictDailyWeather(
        self,
        request: inference_pb2.PredictDailyWeatherRequest,
        context: grpc.ServicerContext,
    ) -> inference_pb2.PredictDailyWeatherResponse:
        """PredictDailyWeather runs ingress validation, feature transformations, and daily forecasting."""
        try:
            validate_daily_request(request)

            issue_time_dt = floor_to_hour(request.issue_time.ToDatetime().replace(tzinfo=UTC))
            aligned_issue_time = Timestamp()
            aligned_issue_time.FromDatetime(issue_time_dt)

            grid_issue_dt, prediction_length, eod_step_indices = compute_daily_substep_plan(
                issue_time_dt,
                request.horizon_days,
                DAILY_BUCKET_STEP,
            )

            sorted_observations = sort_observations(request.history)
            observation_df = extract_observation_dataframe(
                sorted_observations,
                step=DAILY_BUCKET_STEP,
                issue_time=grid_issue_dt,
            )

            prepared = prepare_context_and_covariates(
                observation_df,
                is_daily=True,
                steps_per_day=DAILY_BUCKETS_PER_DAY,
            )
            past_timestamps = observation_df["timestamp"].tolist()
            future_timestamps = generate_step_future_timestamps(grid_issue_dt, prediction_length, DAILY_BUCKET_STEP)
            lat, lon, elev = _extract_location(request)

            known_past = hourly_known_covariates(
                past_timestamps,
                latitude=lat,
                longitude=lon,
                elevation_m=elev,
                step=DAILY_BUCKET_STEP,
            )
            known_future = hourly_known_covariates(
                future_timestamps,
                latitude=lat,
                longitude=lon,
                elevation_m=elev,
                step=DAILY_BUCKET_STEP,
            )
            past_covariates = {**prepared.past_covariates, **known_past}

            logger.info(
                "daily forecast node=%s context_steps=%d horizon_days=%d substep_horizon=%d "
                "targets=%s past_covariates=%s known_covariates=%s",
                request.node_id,
                len(past_timestamps),
                request.horizon_days,
                prediction_length,
                prepared.target_columns,
                list(prepared.past_covariates.keys()),
                list(known_future.keys()),
            )
            self._warn_if_horizon_exceeds_cap(prediction_length)

            quantiles, quantile_levels = self.backend.predict(
                target=prepared.target,
                past_covariates=past_covariates,
                future_covariates=known_future,
                prediction_length=prediction_length,
            )

            valid_eod = [idx for idx in eod_step_indices if idx < quantiles.shape[1]]
            daily_quantiles = quantiles[:, valid_eod, :]

            predictions = format_daily_predictions(
                node_id=request.node_id,
                issue_time=aligned_issue_time,
                horizon_days=request.horizon_days,
                quantiles=daily_quantiles,
                target_columns=prepared.target_columns,
                quantile_levels=quantile_levels,
            )

            now = datetime.now(UTC)
            computed_at = Timestamp()
            computed_at.FromDatetime(now)
        except ValidationError as validation_err:
            self._fail_validation(context, validation_err)
            return inference_pb2.PredictDailyWeatherResponse()
        except Exception as inference_err:  # noqa: BLE001 - gRPC boundary must map any failure to INTERNAL
            self._fail_internal(context, "PredictDailyWeather", request.node_id, request.horizon_days, inference_err)
            return inference_pb2.PredictDailyWeatherResponse()

        return inference_pb2.PredictDailyWeatherResponse(
            predictions=predictions,
            computed_at=computed_at,
        )

    def GetModelInfo(
        self,
        request: inference_pb2.GetModelInfoRequest,
        context: grpc.ServicerContext,
    ) -> inference_pb2.GetModelInfoResponse:
        """GetModelInfo returns active model identifier and maximum supported horizon."""
        return inference_pb2.GetModelInfoResponse(
            model_name=self.backend.model_name,
            max_horizon_hours=self.config.max_horizon_hours,
        )


class InferenceServer:
    """InferenceServer manages the gRPC server lifecycle and periodic idle model unloading."""

    def __init__(
        self,
        config: Config,
        backend: ForecastBackend | None = None,
        idle_check_interval_seconds: float = 60.0,
    ):
        """InferenceServer initializes gRPC server and background tasks."""
        self.config = config
        self._idle_check_interval_seconds = idle_check_interval_seconds
        self.backend = (
            backend
            if backend is not None
            else create_backend(
                backend_name=config.model_backend,
                model_name=config.model_name,
                idle_timeout_seconds=config.idle_timeout_seconds,
                timestral_symmetric_averaging=config.timestral_symmetric_averaging,
            )
        )
        self.servicer = InferenceServicer(self.backend, self.config)
        self._server = grpc.server(futures.ThreadPoolExecutor(max_workers=config.max_workers))
        inference_pb2_grpc.add_InferenceServiceServicer_to_server(self.servicer, self._server)
        self.health_servicer = health.HealthServicer()
        health_pb2_grpc.add_HealthServicer_to_server(self.health_servicer, self._server)
        self.bound_port = self._server.add_insecure_port(f"{config.host}:{config.port}")

        self._stop_event = threading.Event()
        self._idle_thread = threading.Thread(target=self._idle_monitor, daemon=True)

    def _idle_monitor(self) -> None:
        """_idle_monitor periodically triggers idle model eviction."""
        while not self._stop_event.wait(timeout=self._idle_check_interval_seconds):
            if self.backend.maybe_unload_idle():
                logger.info("idle model successfully evicted from memory")

    def start(self) -> None:
        """Start begins serving gRPC requests and starts the idle monitor thread."""
        self.health_servicer.set("", health_pb2.HealthCheckResponse.SERVING)
        self.health_servicer.set("ready", health_pb2.HealthCheckResponse.SERVING)
        self._server.start()
        self._idle_thread.start()
        logger.info("inference server started on %s:%d", self.config.host, self.config.port)

    def stop(self, grace: float = 5.0) -> None:
        """Stop shuts down the gRPC server and terminates the idle monitor thread."""
        self.health_servicer.enter_graceful_shutdown()
        self._stop_event.set()
        self._server.stop(grace)
        logger.info("inference server stopped")

    def wait_for_termination(self) -> None:
        """wait_for_termination blocks until the server terminates."""
        self._server.wait_for_termination()
