package readingdata

import (
	"weather-station/common/pb"
	"weather-station/database/repository/timestorage"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func pbStatusToModel(status *protodatabasev1.ReadingStatus) *string {
	if status == nil {
		return nil
	}
	var value string
	switch *status {
	case protodatabasev1.ReadingStatus_READING_STATUS_OKAY:
		value = "okay"
	case protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED:
		value = "degraded"
	case protodatabasev1.ReadingStatus_READING_STATUS_OFFLINE:
		value = "offline"
	default:
		return nil
	}
	return &value
}

func modelStatusToPB(status *string) *protodatabasev1.ReadingStatus {
	if status == nil {
		return nil
	}
	var pbStatus protodatabasev1.ReadingStatus
	switch *status {
	case "okay":
		pbStatus = protodatabasev1.ReadingStatus_READING_STATUS_OKAY
	case "degraded":
		pbStatus = protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED
	case "offline":
		pbStatus = protodatabasev1.ReadingStatus_READING_STATUS_OFFLINE
	default:
		return nil
	}
	return &pbStatus
}

// pbReadingToModel converts a proto Reading into the repository Reading model.
func pbReadingToModel(reading *protodatabasev1.Reading) timestorage.Reading {
	return timestorage.Reading{
		NodeID:       reading.NodeId,
		Timestamp:    reading.Timestamp.AsTime(),
		WindSpeed:    reading.WindSpeed,
		WindGust:     reading.WindGust,
		WindAngle:    reading.WindAngle,
		RawWindSpeed: reading.RawWindSpeed,
		RawWindAngle: reading.RawWindAngle,
		Temperature:  reading.Temperature,
		Humidity:     reading.Humidity,
		Pressure:     reading.Pressure,
		Rain1h:       reading.Rain1H,
		Rain24h:      reading.Rain24H,
		RainRate:     reading.RainRate,
		PM1_0:        reading.Pm1,
		PM2_5:        reading.Pm25,
		PM10_0:       reading.Pm10,
		Status:       pbStatusToModel(reading.Status),
	}
}

// modelReadingToPB converts a repository Reading model into a proto Reading.
func modelReadingToPB(reading timestorage.Reading) *protodatabasev1.Reading {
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
		Status:       modelStatusToPB(reading.Status),
	}
}
