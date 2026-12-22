package weatherstation

import (
	commonmetrics "weather-station/common/metrics"
	"weather-station/common/pb"
	mqttctrl "weather-station/data-ingest/controller/mqtt"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

// classifyReadingStatus derives the stored ReadingStatus from health_flags.
func classifyReadingStatus(healthFlags *int32) *protodatabasev1.ReadingStatus {
	status := protodatabasev1.ReadingStatus_READING_STATUS_OKAY
	if healthFlags != nil {
		for _, fault := range commonmetrics.SensorFaults() {
			if commonmetrics.IsActive(fault, *healthFlags) {
				status = protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED
				break
			}
		}
	}
	return &status
}

// readingToPB converts a controller Reading into a protobuf Reading message.
func readingToPB(reading Reading) *protodatabasev1.Reading {
	return &protodatabasev1.Reading{
		NodeId:       reading.NodeID,
		Timestamp:    pb.Time(reading.Timestamp),
		WindSpeed:    reading.WindSpeed,
		WindGust:     reading.WindGust,
		WindAngle:    reading.WindAngle,
		RawWindSpeed: reading.RawWindSpeed,
		RawWindAngle: reading.RawWindAngle,
		Temperature:  reading.Temperature,
		Humidity:     reading.Humidity,
		Pressure:     reading.Pressure,
		Rain1H:       reading.Rain1h,
		Rain24H:      reading.Rain24h,
		RainRate:     reading.RainRate,
		Pm1:          reading.PM1_0,
		Pm25:         reading.PM2_5,
		Pm10:         reading.PM10_0,
		Status:       classifyReadingStatus(reading.HealthFlags),
	}
}

// readingToTelemetry extracts operational telemetry fields from a controller Reading.
func readingToTelemetry(reading Reading) NodeTelemetry {
	return NodeTelemetry{
		NodeID:           reading.NodeID,
		Timestamp:        reading.Timestamp,
		AnemoStatus:      reading.AnemoStatus,
		AnemoAGC:         reading.AnemoAGC,
		AnemoAGCVariance: reading.AnemoAGCVariance,
		VaneStatus:       reading.VaneStatus,
		VaneAGC:          reading.VaneAGC,
		VaneAGCVariance:  reading.VaneAGCVariance,
		RainStatus:       reading.RainStatus,
		RainAGC:          reading.RainAGC,
		RainAGCVariance:  reading.RainAGCVariance,
		HealthFlags:      reading.HealthFlags,
		PmsErrorCode:     reading.PmsErrorCode,
		ResetReason:      reading.ResetReason,
		BootCount:        reading.BootCount,
		AckRSSI:          reading.AckRSSI,
		AckLQI:           reading.AckLQI,
		RxRSSI:           reading.RxRSSI,
		RxLQI:            reading.RxLQI,
		BufferDropped:    reading.BufferDropped,
	}
}

// readingToMQTT maps the weather fields of a controller Reading for asynchronous MQTT publishing.
func readingToMQTT(reading Reading) mqttctrl.Reading {
	return mqttctrl.Reading{
		NodeID:      reading.NodeID,
		Timestamp:   reading.Timestamp,
		Temperature: reading.Temperature,
		Humidity:    reading.Humidity,
		Pressure:    reading.Pressure,
		WindSpeed:   reading.WindSpeed,
		WindGust:    reading.WindGust,
		WindAngle:   reading.WindAngle,
		Rain1h:      reading.Rain1h,
		Rain24h:     reading.Rain24h,
		RainRate:    reading.RainRate,
		PM1_0:       reading.PM1_0,
		PM2_5:       reading.PM2_5,
		PM10_0:      reading.PM10_0,
	}
}
