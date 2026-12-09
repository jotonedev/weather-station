package timestorage

import "time"

type Reading struct {
	NodeID    string
	Timestamp time.Time

	WindSpeed    *float32
	WindGust     *float32
	WindAngle    *float32
	RawWindSpeed *float32
	RawWindAngle *float32
	Temperature  *float32
	Humidity     *float32
	Pressure     *float32
	Rain1h       *float32
	Rain24h      *float32
	RainRate     *float32
	PM1_0        *int32
	PM2_5        *int32
	PM10_0       *int32
	Status       *string
}

// weatherColumns lists the CopyFrom column order (node_id and ts first).
var weatherColumns = []string{
	"node_id", "ts",
	"wind_speed", "wind_gust", "wind_angle", "raw_wind_speed", "raw_wind_angle",
	"temperature", "humidity", "pressure",
	"rain_1h", "rain_24h", "rain_rate",
	"pm1_0", "pm2_5", "pm10_0",
	"status",
}
