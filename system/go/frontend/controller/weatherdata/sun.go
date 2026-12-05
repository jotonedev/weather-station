package weatherdata

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Sun times use the NOAA solar position approximation, accurate to a few
// minutes, which is enough for day or night classification and sunrise display.
const (
	// sunZenithDeg is the official sunrise and sunset center zenith angle that
	// accounts for solar radius and atmospheric refraction.
	sunZenithDeg = 90.833
	radPerDeg    = math.Pi / 180.0
)

func degToRad(deg float64) float64 {
	return deg * radPerDeg
}

func radToDeg(rad float64) float64 {
	return rad / radPerDeg
}

// sunTimes returns the UTC sunrise and sunset for the UTC date of the given
// time at a latitude and longitude in degrees. Both times are zero when the
// sun stays clear of the horizon all day (polar day or polar night).
func sunTimes(latitude, longitude float64, date time.Time) (sunrise, sunset time.Time) {
	utcDate := date.UTC()
	lngHour := longitude / 15.0
	dayOfYear := float64(utcDate.YearDay())

	sinDec := 0.39782 * math.Sin(degToRad(solarLongitude(lngHour, dayOfYear, 6.0)))
	latRad := degToRad(latitude)
	cosHourAngle := (math.Cos(degToRad(sunZenithDeg)) - sinDec*math.Sin(latRad)) / (math.Cos(math.Asin(sinDec)) * math.Cos(latRad))
	if cosHourAngle > 1 || cosHourAngle < -1 {
		// The sun never crosses the horizon on this day.
		return time.Time{}, time.Time{}
	}

	// The approximation returns the sunrise hour directly and the sunset hour
	// shifted a full day early, because the sunset branch uses the positive
	// hour angle. Adding a day to the sunset keeps both events on a continuous
	// timeline where sunset always follows sunrise, including for longitudes
	// whose events cross UTC midnight.
	sunriseHour := sunEventUTCHour(lngHour, dayOfYear, cosHourAngle, true)
	sunsetHour := sunEventUTCHour(lngHour, dayOfYear, cosHourAngle, false) + 24.0
	// Near the equinoxes the solar longitude wraps past 360 degrees during the
	// day, which can drop the right ascension by 24 hours and push the sunset
	// behind the sunrise. Push the sunset forward until it follows again.
	for sunsetHour <= sunriseHour {
		sunsetHour += 24.0
	}

	dayStart := utcDate.Truncate(24 * time.Hour)
	sunrise = dayStart.Add(time.Duration(sunriseHour * float64(time.Hour)))
	sunset = dayStart.Add(time.Duration(sunsetHour * float64(time.Hour)))

	// Shift the window by whole days onto the solar day the queried time
	// belongs to. A time after the window's sunset moves to the next window,
	// and a time before its sunrise that already falls inside the previous
	// window moves back. A time in a night gap keeps the upcoming window so
	// the labels describe the day that is about to run.
	for !date.Before(sunset) {
		sunrise = sunrise.Add(24 * time.Hour)
		sunset = sunset.Add(24 * time.Hour)
	}
	for date.Before(sunrise) && date.Before(sunset.Add(-24*time.Hour)) {
		sunrise = sunrise.Add(-24 * time.Hour)
		sunset = sunset.Add(-24 * time.Hour)
	}
	return sunrise, sunset
}

// isDayTime reports whether t falls between sunrise and sunset at the given
// coordinates. Polar nights count as night and polar days as day.
func isDayTime(t time.Time, latitude, longitude float64) bool {
	utc := t.UTC()
	sunrise, sunset := sunTimes(latitude, longitude, utc)
	if sunrise.IsZero() || sunset.IsZero() {
		// With the sun never rising or never setting the earlier polar branch
		// already determines the whole day, so compare this date's declination
		// sign with the latitude sign as a fallback for the ambiguous zero case.
		declination := 23.44 * math.Sin(degToRad(360.0/365.0*float64(utc.YearDay()-81)))
		return (declination >= 0) == (latitude >= 0)
	}
	return !utc.Before(sunrise) && utc.Before(sunset)
}

// solarLongitude returns the Sun's true ecliptic longitude in degrees for a
// day of year and the UTC hour the solar position is evaluated at.
func solarLongitude(lngHour, dayOfYear, eventHour float64) float64 {
	t := dayOfYear + (eventHour-lngHour)/24.0
	meanAnomaly := 0.9856*t - 3.289
	return normalizeDeg(meanAnomaly + 1.916*math.Sin(degToRad(meanAnomaly)) + 0.020*math.Sin(degToRad(2*meanAnomaly)) + 282.634)
}

// sunEventUTCHour returns the UTC hour of sunrise or sunset computed from the
// day's cosine of the hour angle. sunrise selects the morning event. The hour
// is deliberately not wrapped into [0, 24) so events that cross UTC midnight
// keep their natural ordering on a continuous timeline.
func sunEventUTCHour(lngHour, dayOfYear, cosHourAngle float64, sunrise bool) float64 {
	eventHour := 18.0
	if sunrise {
		eventHour = 6.0
	}
	t := dayOfYear + (eventHour-lngHour)/24.0
	longitude := solarLongitude(lngHour, dayOfYear, eventHour)
	rightAscension := normalizeDeg(radToDeg(math.Atan(0.91764 * math.Tan(degToRad(longitude)))))
	// Shift the right ascension into the same quadrant as the true longitude.
	rightAscension += 180.0 * math.Floor(longitude/180.0-rightAscension/180.0+0.5)
	raHours := rightAscension / 15.0

	hourAngle := radToDeg(math.Acos(cosHourAngle))
	if sunrise {
		hourAngle = 360.0 - hourAngle
	}
	hourAngleHours := hourAngle / 15.0
	localMeanTime := hourAngleHours + raHours - 0.06571*t - 6.622
	return localMeanTime - lngHour
}

// sunArcDot maps the fraction of the day elapsed between sunrise and sunset
// to a point on a top semicircle arc drawn at uniform angular speed from left
// to right.
func sunArcDot(progress float64) (x, y float64) {
	progress = math.Max(0, math.Min(1, progress))
	radius := 90.0
	angle := math.Pi * (1.0 - progress)
	x = 100.0 + radius*math.Cos(angle)
	y = 90.0 - radius*math.Sin(angle)
	return x, y
}

// sunElapsedPath returns an SVG path drawing the elapsed portion of a top
// semicircle arc from left (sunrise) up to progress in [0, 1].
func sunElapsedPath(cx, cy, radius, progress float64) string {
	progress = math.Max(0, math.Min(1, progress))
	if progress <= 0 {
		return ""
	}
	segments := max(1, int(math.Ceil(24*progress)))
	var b strings.Builder
	for i := 0; i <= segments; i++ {
		frac := progress * float64(i) / float64(segments)
		angle := math.Pi * (1.0 - frac)
		x := cx + radius*math.Cos(angle)
		y := cy - radius*math.Sin(angle)
		command := "L"
		if i == 0 {
			command = "M"
		}
		fmt.Fprintf(&b, "%s %.1f %.1f ", command, x, y)
	}
	return strings.TrimSpace(b.String())
}

// semicirclePath returns an SVG path drawing a top semicircle with the given
// radius centered at (cx, cy), sampled into straight segments from left to right.
func semicirclePath(cx, cy, radius float64) string {
	segments := 24
	var b strings.Builder
	for i := 0; i <= segments; i++ {
		angle := math.Pi - math.Pi*float64(i)/float64(segments)
		x := cx + radius*math.Cos(angle)
		y := cy - radius*math.Sin(angle)
		command := "L"
		if i == 0 {
			command = "M"
		}
		fmt.Fprintf(&b, "%s %.1f %.1f ", command, x, y)
	}
	return strings.TrimSpace(b.String())
}

func normalizeDeg(angle float64) float64 {
	angle = math.Mod(angle, 360.0)
	if angle < 0 {
		angle += 360.0
	}
	return angle
}
