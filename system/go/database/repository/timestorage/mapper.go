package timestorage

import (
	"weather-station/common/value"
)

// rowScanner abstracts *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

func extractValues(reading Reading) []any {
	return []any{
		reading.NodeID, reading.Timestamp,
		value.Nullable(reading.WindSpeed), value.Nullable(reading.WindGust), value.Nullable(reading.WindAngle), value.Nullable(reading.RawWindSpeed), value.Nullable(reading.RawWindAngle),
		value.Nullable(reading.Temperature), value.Nullable(reading.Humidity), value.Nullable(reading.Pressure),
		value.Nullable(reading.Rain1h), value.Nullable(reading.Rain24h), value.Nullable(reading.RainRate),
		value.Nullable(reading.PM1_0), value.Nullable(reading.PM2_5), value.Nullable(reading.PM10_0),
		value.Nullable(reading.Status),
	}
}

// scanReading reads a weather row into a Reading, using a nil field for a NULL source column.
func scanReading(row rowScanner) (Reading, error) {
	var reading Reading
	err := row.Scan(
		&reading.NodeID, &reading.Timestamp,
		&reading.WindSpeed, &reading.WindGust, &reading.WindAngle, &reading.RawWindSpeed, &reading.RawWindAngle,
		&reading.Temperature, &reading.Humidity, &reading.Pressure,
		&reading.Rain1h, &reading.Rain24h, &reading.RainRate,
		&reading.PM1_0, &reading.PM2_5, &reading.PM10_0,
		&reading.Status,
	)
	return reading, err
}
