package weatherdata

import (
	"math"
	"strings"
	"testing"
	"time"
)

// turinLat and turinLon are the Turin coordinates used as a mid-latitude
// reference where the NOAA sun-time approximation stays within a few minutes.
const (
	turinLat = 45.0703
	turinLon = 7.6869
)

func TestSunTimesAtSolstices(t *testing.T) {
	testCases := []struct {
		name           string
		date           time.Time
		wantSunriseMin time.Time
		wantSunriseMax time.Time
		wantSunsetMin  time.Time
		wantSunsetMax  time.Time
	}{
		{
			name:           "summer solstice Turin",
			date:           time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC),
			wantSunriseMin: time.Date(2026, 6, 21, 3, 0, 0, 0, time.UTC),
			wantSunriseMax: time.Date(2026, 6, 21, 4, 30, 0, 0, time.UTC),
			wantSunsetMin:  time.Date(2026, 6, 21, 18, 45, 0, 0, time.UTC),
			wantSunsetMax:  time.Date(2026, 6, 21, 20, 0, 0, 0, time.UTC),
		},
		{
			name:           "winter solstice Turin",
			date:           time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
			wantSunriseMin: time.Date(2026, 12, 21, 6, 45, 0, 0, time.UTC),
			wantSunriseMax: time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC),
			wantSunsetMin:  time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC),
			wantSunsetMax:  time.Date(2026, 12, 21, 16, 30, 0, 0, time.UTC),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			sunrise, sunset := sunTimes(turinLat, turinLon, testCase.date)
			if sunrise.Before(testCase.wantSunriseMin) || sunrise.After(testCase.wantSunriseMax) {
				t.Fatalf("sunrise = %v, want between %v and %v", sunrise, testCase.wantSunriseMin, testCase.wantSunriseMax)
			}
			if sunset.Before(testCase.wantSunsetMin) || sunset.After(testCase.wantSunsetMax) {
				t.Fatalf("sunset = %v, want between %v and %v", sunset, testCase.wantSunsetMin, testCase.wantSunsetMax)
			}
		})
	}
}

func TestIsDayTime(t *testing.T) {
	summer := time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC)
	winter := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

	testCases := []struct {
		name     string
		at       time.Time
		lat, lon float64
		wantDay  bool
	}{
		{"midday in Turin is day", summer.Add(12 * time.Hour), turinLat, turinLon, true},
		{"midnight in Turin is night", summer.Add(0), turinLat, turinLon, false},
		{"late evening in Turin is night", summer.Add(21*time.Hour + 30*time.Minute), turinLat, turinLon, false},
		{"early morning in Turin is day", summer.Add(5 * time.Hour), turinLat, turinLon, true},
		{"polar midnight sun is day", summer, 78.2232, 15.6, true},
		{"polar night is night", winter.Add(12 * time.Hour), 78.2232, 15.6, false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := isDayTime(testCase.at, testCase.lat, testCase.lon); got != testCase.wantDay {
				t.Fatalf("isDayTime(%v, %v, %v) = %v, want %v", testCase.at, testCase.lat, testCase.lon, got, testCase.wantDay)
			}
		})
	}
}

func TestSunTimesKeepOrderAcrossUTCMidnight(t *testing.T) {
	// Denver sits at a longitude whose sunset crosses UTC midnight in summer,
	// and Tokyo whose sunrise crosses it backwards. Both longitudes must keep
	// sunset after sunrise on a continuous timeline.
	summer := time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC)

	t.Run("denver sunset lands after UTC midnight", func(t *testing.T) {
		// Query at midday so the window frames the full June 21 solar day.
		noon := summer.Add(12 * time.Hour)
		sunrise, sunset := sunTimes(39.7392, -104.9903, noon)
		if !sunrise.Before(sunset) {
			t.Fatalf("sunrise %v not before sunset %v", sunrise, sunset)
		}
		if !sunset.After(summer.Add(24 * time.Hour)) {
			t.Fatalf("sunset %v should fall on the next UTC day", sunset)
		}
		if !sunset.After(summer.Add(24 * time.Hour)) {
			t.Fatalf("sunset %v should fall on the next UTC day", sunset)
		}
		dayLength := sunset.Sub(sunrise)
		if dayLength < 14*time.Hour || dayLength > 16*time.Hour {
			t.Fatalf("day length %v outside the plausible June range", dayLength)
		}
	})

	t.Run("tokyo day classification spans the UTC day", func(t *testing.T) {
		testCases := []struct {
			name    string
			at      time.Time
			wantDay bool
		}{
			{"late morning JST is day", time.Date(2026, 6, 21, 2, 0, 0, 0, time.UTC), true},
			{"evening JST is night", time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC), false},
			{"after the next sunrise is day", time.Date(2026, 6, 21, 20, 0, 0, 0, time.UTC), true},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				if got := isDayTime(testCase.at, 35.6762, 139.6503); got != testCase.wantDay {
					t.Fatalf("isDayTime(%v) = %v, want %v", testCase.at, got, testCase.wantDay)
				}
			})
		}
	})
}

func TestSunTimesKeepOrderNearEquinoxes(t *testing.T) {
	// Near the equinoxes the solar longitude wraps past 360 degrees during the
	// day, which used to push the sunset behind the sunrise for longitudes
	// where the right ascension drops by a day. Denver on March 20 exercises
	// the wrap; scan the days around both equinoxes to keep the ordering.
	locations := []struct {
		name     string
		lat, lon float64
	}{
		{"denver", 39.7392, -104.9903},
		{"turin", turinLat, turinLon},
		{"tokyo", 35.6762, 139.6503},
	}
	for _, equinox := range []time.Time{
		time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC),
	} {
		for day := -2; day <= 2; day++ {
			date := equinox.AddDate(0, 0, day)
			for _, loc := range locations {
				// Query at midday so the window frames the full solar day.
				noon := date.Add(12 * time.Hour)
				sunrise, sunset := sunTimes(loc.lat, loc.lon, noon)
				if !sunrise.Before(sunset) {
					t.Fatalf("%s %v: sunrise %v not before sunset %v", loc.name, date.Format("2006-01-02"), sunrise, sunset)
				}
				dayLength := sunset.Sub(sunrise)
				if dayLength < 10*time.Hour || dayLength > 14*time.Hour {
					t.Fatalf("%s %v: day length %v outside the plausible equinox range", loc.name, date.Format("2006-01-02"), dayLength)
				}
			}
		}
	}
}

func TestNormalizeDegWrapsNegativeAngles(t *testing.T) {
	testCases := []struct {
		angle float64
		want  float64
	}{
		{-90, 270},
		{-360, 0},
		{-370, 350},
		{90, 90},
		{360, 0},
	}
	for _, testCase := range testCases {
		if got := normalizeDeg(testCase.angle); math.Abs(got-testCase.want) > 1e-9 {
			t.Fatalf("normalizeDeg(%v) = %v, want %v", testCase.angle, got, testCase.want)
		}
	}
}

func TestSunArcDot(t *testing.T) {
	testCases := []struct {
		name     string
		progress float64
		wantX    float64
		wantY    float64
	}{
		{"sunrise sits on the left end", 0, 10, 90},
		{"quarter day sits at 45 degrees along the arc", 0.25, 100 - 90*math.Cos(math.Pi/4), 90 - 90*math.Sin(math.Pi/4)},
		{"sunset sits on the right end", 1, 190, 90},
		{"noon sits at the top", 0.5, 100, 0},
		{"past sunset clamps to the right end", 1.4, 190, 90},
		{"before sunrise clamps to the left end", -0.3, 10, 90},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			x, y := sunArcDot(testCase.progress)
			if math.Abs(x-testCase.wantX) > 0.01 || math.Abs(y-testCase.wantY) > 0.01 {
				t.Fatalf("sunArcDot(%v) = (%v, %v), want (%v, %v)", testCase.progress, x, y, testCase.wantX, testCase.wantY)
			}
		})
	}
}

func TestSunElapsedPath(t *testing.T) {
	if got := sunElapsedPath(100, 90, 90, 0); got != "" {
		t.Fatalf("sunElapsedPath(0) = %q, want empty", got)
	}
	half := sunElapsedPath(100, 90, 90, 0.5)
	if !strings.HasPrefix(half, "M 10.0 90.0") || !strings.HasSuffix(half, "100.0 0.0") {
		t.Fatalf("sunElapsedPath(0.5) = %q, want start 10.0 90.0 and end 100.0 0.0", half)
	}
	full := sunElapsedPath(100, 90, 90, 1.0)
	if !strings.HasPrefix(full, "M 10.0 90.0") || !strings.HasSuffix(full, "190.0 90.0") {
		t.Fatalf("sunElapsedPath(1.0) = %q, want start 10.0 90.0 and end 190.0 90.0", full)
	}
}

func TestSemicirclePath(t *testing.T) {
	path := semicirclePath(100, 90, 90)
	if path == "" {
		t.Fatal("semicirclePath returned an empty path")
	}
	if !strings.HasPrefix(path, "M 10.0 90.0") {
		t.Fatalf("semicirclePath should start at the left endpoint, got %q", path)
	}
	if !strings.HasSuffix(path, "190.0 90.0") {
		t.Fatalf("semicirclePath should end at the right endpoint, got %q", path)
	}
}
