package weatherstation

import (
	"context"
	"fmt"
	"math"
	"time"

	"weather-station/common/errs"

	"go.uber.org/fx"
	"go.uber.org/zap"

	mqttctrl "weather-station/data-ingest/controller/mqtt"
	"weather-station/data-ingest/gateway/database"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

// ReadingPublisher publishes persisted weather readings asynchronously.
type ReadingPublisher interface {
	PublishReadings(readings []mqttctrl.Reading)
}

// Controller handles business logic for incoming weather station readings.
type Controller struct {
	log                *zap.Logger
	db                 *database.Gateway
	telemetry          *TelemetryStore
	tempGuard          *temperatureGuard
	publisher          ReadingPublisher
	windAngleOffsetDeg float64
}

// ControllerParams defines dependencies for Controller.
type ControllerParams struct {
	fx.In

	Logger    *zap.Logger
	Database  *database.Gateway
	Telemetry *TelemetryStore
	Publisher ReadingPublisher
	Config    Config
}

// New creates a new weatherstation Controller instance.
func New(params ControllerParams) (*Controller, error) {
	return &Controller{
		log:                params.Logger,
		db:                 params.Database,
		telemetry:          params.Telemetry,
		tempGuard:          newTemperatureGuard(),
		publisher:          params.Publisher,
		windAngleOffsetDeg: params.Config.WindAngleOffsetDeg,
	}, nil
}

// StoreReading validates and forwards a weather reading to the database gateway.
func (c *Controller) StoreReading(ctx context.Context, reading Reading) error {
	if reading.NodeID == "" {
		return errs.ErrMissingNodeID
	}
	if err := validateReading(&reading); err != nil {
		return err
	}
	if reading.Timestamp.IsZero() {
		reading.Timestamp = time.Now().UTC()
	}
	reading.WindAngle = applyWindAngleOffset(reading.WindAngle, c.windAngleOffsetDeg)

	batch := []Reading{reading}
	plan := c.tempGuard.evaluate(batch)
	spiked := c.stripTemperatureSpikes(batch, plan)
	reading = batch[0]

	if c.db.MaintenanceMode() {
		c.logMaintenanceReading(reading, 0, 1)
		c.tempGuard.commit(plan)
		if c.telemetry != nil {
			c.telemetry.Update(readingToTelemetry(reading))
		}
		return nil
	}

	pbReading := readingToPB(reading)
	if spiked[0] {
		degraded := protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED
		pbReading.Status = &degraded
	}
	if err := c.db.StoreReading(ctx, pbReading); err != nil {
		return fmt.Errorf("store reading for node %q: %w", reading.NodeID, err)
	}
	c.tempGuard.commit(plan)
	if c.telemetry != nil {
		c.telemetry.Update(readingToTelemetry(reading))
	}
	if c.publisher != nil {
		c.publisher.PublishReadings([]mqttctrl.Reading{readingToMQTT(reading)})
	}

	return nil
}

// StoreReadings validates and forwards a batch of weather readings to the database gateway.
func (c *Controller) StoreReadings(ctx context.Context, readings []Reading) error {
	if len(readings) == 0 {
		return nil
	}

	now := time.Now().UTC()
	for index := range readings {
		if readings[index].NodeID == "" {
			return fmt.Errorf("reading at index %d: %w", index, errs.ErrMissingNodeID)
		}
		if err := validateReading(&readings[index]); err != nil {
			return fmt.Errorf("reading at index %d: %w", index, err)
		}
		if readings[index].Timestamp.IsZero() {
			readings[index].Timestamp = now
		}
		readings[index].WindAngle = applyWindAngleOffset(readings[index].WindAngle, c.windAngleOffsetDeg)
	}

	plan := c.tempGuard.evaluate(readings)
	spiked := c.stripTemperatureSpikes(readings, plan)

	if c.db.MaintenanceMode() {
		for index, reading := range readings {
			c.logMaintenanceReading(reading, index, len(readings))
		}
		c.tempGuard.commit(plan)
		if c.telemetry != nil {
			for _, reading := range readings {
				c.telemetry.Update(readingToTelemetry(reading))
			}
		}
		return nil
	}

	pbReadings := make([]*protodatabasev1.Reading, 0, len(readings))
	for index, reading := range readings {
		pbReading := readingToPB(reading)
		if spiked[index] {
			degraded := protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED
			pbReading.Status = &degraded
		}
		pbReadings = append(pbReadings, pbReading)
	}

	if err := c.db.StoreReadings(ctx, pbReadings); err != nil {
		return fmt.Errorf("store readings batch: %w", err)
	}
	c.tempGuard.commit(plan)
	if c.telemetry != nil {
		for _, reading := range readings {
			c.telemetry.Update(readingToTelemetry(reading))
		}
	}
	if c.publisher != nil {
		mqttReadings := make([]mqttctrl.Reading, 0, len(readings))
		for _, reading := range readings {
			mqttReadings = append(mqttReadings, readingToMQTT(reading))
		}
		c.publisher.PublishReadings(mqttReadings)
	}

	return nil
}

func (c *Controller) stripTemperatureSpikes(readings []Reading, plan tempGuardPlan) map[int]bool {
	if len(plan.spikes) == 0 {
		return nil
	}
	spiked := make(map[int]bool, len(plan.spikes))
	for _, spike := range plan.spikes {
		readings[spike.Index].Temperature = nil
		spiked[spike.Index] = true
		c.log.Warn("Stripped temperature spike exceeding rate-of-change limit",
			zap.String("node_id", readings[spike.Index].NodeID),
			zap.Time("timestamp", readings[spike.Index].Timestamp),
			zap.Float32("temperature_c", spike.Temperature),
			zap.Float32("prev_temperature_c", spike.PrevTemp),
			zap.Duration("elapsed", spike.Elapsed),
			zap.Float64("max_delta_c", spike.AllowedDelta),
		)
	}
	return spiked
}

func (c *Controller) logMaintenanceReading(reading Reading, index, batchSize int) {
	fields := []zap.Field{
		zap.Bool("maintenance", true),
		zap.String("node_id", reading.NodeID),
		zap.Time("timestamp", reading.Timestamp),
		zap.Any("reading", reading),
	}
	if batchSize > 1 {
		fields = append(fields,
			zap.Int("batch_index", index),
			zap.Int("batch_size", batchSize),
		)
	}
	c.log.Info("Maintenance mode reading", fields...)
}

// validateReading checks sensor fields against physical and operating bounds
// so corrupted or impossible station values are rejected. Temperature is
// bounded to [-20, 50] °C. Health fields are diagnostic counters and pass
// through unchanged, so unusual or absent link and boot values never drop a
// valid weather sample.
func validateReading(reading *Reading) error {
	floatFields := []struct {
		name  string
		value *float32
		min   float32
		max   float32
	}{
		{"temperature", reading.Temperature, -20, 50},
		{"humidity", reading.Humidity, 0, 100},
		{"pressure", reading.Pressure, 300, 1200},
		{"wind_speed", reading.WindSpeed, 0, 150},
		{"wind_gust", reading.WindGust, 0, 150},
		{"raw_wind_speed", reading.RawWindSpeed, 0, 150},
		{"wind_angle", reading.WindAngle, 0, 360},
		{"raw_wind_angle", reading.RawWindAngle, 0, 360},
		{"rain_1h", reading.Rain1h, 0, 3000},
		{"rain_24h", reading.Rain24h, 0, 3000},
		{"rain_rate", reading.RainRate, 0, 3000},
	}
	for _, field := range floatFields {
		if !inRange(field.value, field.min, field.max) {
			return errs.Wrap(errs.CodeInvalidArgument, "sensor value out of range: "+field.name, errs.ErrReadingOutOfRange)
		}
	}

	intFields := []struct {
		name  string
		value *int32
		min   int32
		max   int32
	}{
		{"pm1_0", reading.PM1_0, 0, 2000},
		{"pm2_5", reading.PM2_5, 0, 2000},
		{"pm10_0", reading.PM10_0, 0, 2000},
		{"anemo_status", reading.AnemoStatus, 0, 255},
		{"anemo_agc", reading.AnemoAGC, 0, 255},
		// AGC variance is uint16_t on the MCU, so degraded magnets report
		// values well above 255.
		{"anemo_agc_variance", reading.AnemoAGCVariance, 0, 65535},
		{"vane_status", reading.VaneStatus, 0, 255},
		{"vane_agc", reading.VaneAGC, 0, 255},
		{"vane_agc_variance", reading.VaneAGCVariance, 0, 65535},
		{"rain_status", reading.RainStatus, 0, 255},
		{"rain_agc", reading.RainAGC, 0, 255},
		{"rain_agc_variance", reading.RainAGCVariance, 0, 65535},
	}
	for _, field := range intFields {
		if !inRange(field.value, field.min, field.max) {
			return errs.Wrap(errs.CodeInvalidArgument, "sensor value out of range: "+field.name, errs.ErrReadingOutOfRange)
		}
	}
	return nil
}

func inRange[T float32 | int32](value *T, min, max T) bool {
	if value == nil {
		return true
	}
	return *value >= min && *value <= max
}

// applyWindAngleOffset shifts a wind angle by offsetDeg degrees and wraps the result to [0, 360).
func applyWindAngleOffset(angle *float32, offsetDeg float64) *float32 {
	if angle == nil || offsetDeg == 0 {
		return angle
	}
	adjusted := math.Mod(float64(*angle)+offsetDeg, 360)
	if adjusted < 0 {
		adjusted += 360
	}
	result := float32(adjusted)
	if result >= 360 || result == 0 {
		result = 0
	}
	return &result
}
