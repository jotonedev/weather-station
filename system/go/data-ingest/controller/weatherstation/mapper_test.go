package weatherstation

import (
	"testing"
	"time"

	"weather-station/common/pb"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

func assertPBFloat32Ptr(t *testing.T, fieldName string, got *float32, want float32) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %v", fieldName, want)
	}
	if *got != want {
		t.Fatalf("%s = %v, want %v", fieldName, *got, want)
	}
}

func assertPBInt32Ptr(t *testing.T, fieldName string, got *int32, want int32) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %v", fieldName, want)
	}
	if *got != want {
		t.Fatalf("%s = %v, want %v", fieldName, *got, want)
	}
}

func assertPBFloat32Nil(t *testing.T, fieldName string, got *float32) {
	t.Helper()
	if got != nil {
		t.Fatalf("%s = %v, want nil", fieldName, *got)
	}
}

func assertPBInt32Nil(t *testing.T, fieldName string, got *int32) {
	t.Helper()
	if got != nil {
		t.Fatalf("%s = %v, want nil", fieldName, *got)
	}
}

func TestReadingToPB(t *testing.T) {
	testTime := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)

	testCases := []struct {
		name  string
		input Reading
		check func(t *testing.T, pbReading *protodatabasev1.Reading)
	}{
		{
			name: "converts all populated fields",
			input: Reading{
				NodeID:           "node-1",
				Timestamp:        testTime,
				WindSpeed:        new(float32(3.2)),
				WindGust:         new(float32(6.4)),
				WindAngle:        new(float32(180.5)),
				RawWindSpeed:     new(float32(3.4)),
				RawWindAngle:     new(float32(181.0)),
				Temperature:      new(float32(23.4)),
				Humidity:         new(float32(56.7)),
				Pressure:         new(float32(1012.8)),
				Rain1h:           new(float32(0.4)),
				Rain24h:          new(float32(4.2)),
				RainRate:         new(float32(1.1)),
				PM1_0:            new(int32(8)),
				PM2_5:            new(int32(15)),
				PM10_0:           new(int32(24)),
				AnemoStatus:      new(int32(1)),
				AnemoAGC:         new(int32(110)),
				AnemoAGCVariance: new(int32(5)),
				VaneStatus:       new(int32(2)),
				VaneAGC:          new(int32(120)),
				VaneAGCVariance:  new(int32(6)),
				RainStatus:       new(int32(3)),
				RainAGC:          new(int32(130)),
				RainAGCVariance:  new(int32(7)),
				HealthFlags:      new(int32(4)),
				ResetReason:      new(int32(5)),
				BootCount:        new(int32(6)),
				AckRSSI:          new(int32(-60)),
				AckLQI:           new(int32(220)),
				RxRSSI:           new(int32(-65)),
				RxLQI:            new(int32(210)),
				BufferDropped:    new(int32(8)),
			},
			check: func(t *testing.T, pbReading *protodatabasev1.Reading) {
				if pbReading.NodeId != "node-1" {
					t.Fatalf("NodeId = %q, want node-1", pbReading.NodeId)
				}
				if !pb.FromTime(pbReading.Timestamp).Equal(testTime) {
					t.Fatalf("Timestamp = %v, want %v", pbReading.Timestamp, testTime)
				}
				assertPBFloat32Ptr(t, "WindSpeed", pbReading.WindSpeed, 3.2)
				assertPBFloat32Ptr(t, "WindGust", pbReading.WindGust, 6.4)
				assertPBFloat32Ptr(t, "WindAngle", pbReading.WindAngle, 180.5)
				assertPBFloat32Ptr(t, "RawWindSpeed", pbReading.RawWindSpeed, 3.4)
				assertPBFloat32Ptr(t, "RawWindAngle", pbReading.RawWindAngle, 181.0)
				assertPBFloat32Ptr(t, "Temperature", pbReading.Temperature, 23.4)
				assertPBFloat32Ptr(t, "Humidity", pbReading.Humidity, 56.7)
				assertPBFloat32Ptr(t, "Pressure", pbReading.Pressure, 1012.8)
				assertPBFloat32Ptr(t, "Rain1H", pbReading.Rain1H, 0.4)
				assertPBFloat32Ptr(t, "Rain24H", pbReading.Rain24H, 4.2)
				assertPBFloat32Ptr(t, "RainRate", pbReading.RainRate, 1.1)
				assertPBInt32Ptr(t, "Pm1", pbReading.Pm1, 8)
				assertPBInt32Ptr(t, "Pm25", pbReading.Pm25, 15)
				assertPBInt32Ptr(t, "Pm10", pbReading.Pm10, 24)
				if pbReading.GetStatus() != protodatabasev1.ReadingStatus_READING_STATUS_DEGRADED {
					t.Fatalf("Status = %v, want DEGRADED (health_flags=4 misses AHT/BMP OK bits)", pbReading.GetStatus())
				}
			},
		},
		{
			name: "converts empty optional fields to nil",
			input: Reading{
				NodeID:    "node-2",
				Timestamp: testTime,
			},
			check: func(t *testing.T, pbReading *protodatabasev1.Reading) {
				if pbReading.NodeId != "node-2" {
					t.Fatalf("NodeId = %q, want node-2", pbReading.NodeId)
				}
				if !pb.FromTime(pbReading.Timestamp).Equal(testTime) {
					t.Fatalf("Timestamp = %v, want %v", pbReading.Timestamp, testTime)
				}
				assertPBFloat32Nil(t, "WindSpeed", pbReading.WindSpeed)
				assertPBFloat32Nil(t, "WindAngle", pbReading.WindAngle)
				assertPBFloat32Nil(t, "RawWindSpeed", pbReading.RawWindSpeed)
				assertPBFloat32Nil(t, "RawWindAngle", pbReading.RawWindAngle)
				assertPBFloat32Nil(t, "Temperature", pbReading.Temperature)
				assertPBFloat32Nil(t, "Humidity", pbReading.Humidity)
				assertPBFloat32Nil(t, "Pressure", pbReading.Pressure)
				assertPBFloat32Nil(t, "Rain1H", pbReading.Rain1H)
				assertPBFloat32Nil(t, "Rain24H", pbReading.Rain24H)
				assertPBFloat32Nil(t, "RainRate", pbReading.RainRate)
				assertPBInt32Nil(t, "Pm1", pbReading.Pm1)
				assertPBInt32Nil(t, "Pm25", pbReading.Pm25)
				assertPBInt32Nil(t, "Pm10", pbReading.Pm10)
				if pbReading.GetStatus() != protodatabasev1.ReadingStatus_READING_STATUS_OKAY {
					t.Fatalf("Status = %v, want OKAY when HealthFlags is nil", pbReading.GetStatus())
				}
			},
		},
		{
			name: "preserves explicit zero values on optional pointers",
			input: Reading{
				NodeID:      "node-3",
				Timestamp:   testTime,
				Temperature: new(float32(0)),
				Rain1h:      new(float32(0)),
				PM1_0:       new(int32(0)),
				HealthFlags: new(int32(7)),
			},
			check: func(t *testing.T, pbReading *protodatabasev1.Reading) {
				assertPBFloat32Ptr(t, "Temperature", pbReading.Temperature, 0)
				assertPBFloat32Ptr(t, "Rain1H", pbReading.Rain1H, 0)
				assertPBInt32Ptr(t, "Pm1", pbReading.Pm1, 0)
				assertPBFloat32Nil(t, "WindSpeed", pbReading.WindSpeed)
				assertPBInt32Nil(t, "Pm25", pbReading.Pm25)
				if pbReading.GetStatus() != protodatabasev1.ReadingStatus_READING_STATUS_OKAY {
					t.Fatalf("Status = %v, want OKAY when all OK bits set", pbReading.GetStatus())
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := readingToPB(testCase.input)
			testCase.check(t, result)
		})
	}
}
