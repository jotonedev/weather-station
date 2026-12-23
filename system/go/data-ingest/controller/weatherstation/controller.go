package weatherstation

import (
	"context"
	"fmt"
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
	log       *zap.Logger
	db        *database.Gateway
	telemetry *TelemetryStore
	publisher ReadingPublisher
}

// ControllerParams defines dependencies for Controller.
type ControllerParams struct {
	fx.In

	Logger    *zap.Logger
	Database  *database.Gateway
	Telemetry *TelemetryStore
	Publisher ReadingPublisher
}

// New creates a new weatherstation Controller instance.
func New(params ControllerParams) (*Controller, error) {
	return &Controller{
		log:       params.Logger,
		db:        params.Database,
		telemetry: params.Telemetry,
		publisher: params.Publisher,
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

	if c.db.MaintenanceMode() {
		c.logMaintenanceReading(reading, 0, 1)
		if c.telemetry != nil {
			c.telemetry.Update(readingToTelemetry(reading))
		}
		return nil
	}

	pbReading := readingToPB(reading)
	if err := c.db.StoreReading(ctx, pbReading); err != nil {
		return fmt.Errorf("store reading for node %q: %w", reading.NodeID, err)
	}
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

	pbReadings := make([]*protodatabasev1.Reading, 0, len(readings))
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
		pbReadings = append(pbReadings, readingToPB(readings[index]))
	}

	if c.db.MaintenanceMode() {
		for index, reading := range readings {
			c.logMaintenanceReading(reading, index, len(readings))
		}
		if c.telemetry != nil {
			for _, reading := range readings {
				c.telemetry.Update(readingToTelemetry(reading))
			}
		}
		return nil
	}

	if err := c.db.StoreReadings(ctx, pbReadings); err != nil {
		return fmt.Errorf("store readings batch: %w", err)
	}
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

// validateReading checks sensor fields against wide physical bounds so only
// values a real station can never produce are rejected. Health fields are
// diagnostic counters and pass through unchanged, so unusual or absent link
// and boot values never drop a valid weather sample.
func validateReading(reading *Reading) error {
	floatFields := []struct {
		name  string
		value *float32
		min   float32
		max   float32
	}{
		{"temperature", reading.Temperature, -100, 100},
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
