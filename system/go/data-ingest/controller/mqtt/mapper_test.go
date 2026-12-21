package mqtt

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	mqttgw "weather-station/data-ingest/gateway/mqtt"
)

func float32Ptr(v float32) *float32 { return &v }
func int32Ptr(v int32) *int32       { return &v }

func TestSanitizeID(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		{"plain alphanumeric", "station-alpha_1", "station-alpha_1"},
		{"replaces spaces and slashes", "home/roof station 1", "home_roof_station_1"},
		{"empty falls back to unknown", "   ", "unknown"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sanitizeID(tc.input); got != tc.want {
				t.Fatalf("sanitizeID(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestBuildDiscoveryMessages(t *testing.T) {
	cfg := mqttgw.Config{
		Enabled:          true,
		TopicPrefix:      "weather-station",
		DiscoveryEnabled: true,
		DiscoveryPrefix:  "homeassistant",
		QoS:              1,
	}

	msgs, err := buildDiscoveryMessages(cfg, "weather-mast")
	if err != nil {
		t.Fatalf("buildDiscoveryMessages() unexpected error = %v", err)
	}
	if len(msgs) != 12 {
		t.Fatalf("len(msgs) = %d, want 12", len(msgs))
	}

	seen := make(map[string]discoveryConfig, len(msgs))
	for _, msg := range msgs {
		if !msg.Retain {
			t.Fatalf("discovery message %q must be retained", msg.Topic)
		}
		if msg.QoS != cfg.QoS {
			t.Fatalf("discovery message %q QoS = %d, want %d", msg.Topic, msg.QoS, cfg.QoS)
		}
		if strings.Contains(msg.Topic, "timestamp") || strings.Contains(msg.Topic, "status") {
			t.Fatalf("unexpected non-weather discovery topic %q", msg.Topic)
		}

		var payload discoveryConfig
		if err := json.Unmarshal(msg.Payload, &payload); err != nil {
			t.Fatalf("invalid discovery JSON for %q: %v", msg.Topic, err)
		}
		if payload.AvailabilityTopic != "weather-station/availability" {
			t.Fatalf("availability_topic = %q, want weather-station/availability", payload.AvailabilityTopic)
		}
		if len(payload.Device.Identifiers) != 1 || payload.Device.Identifiers[0] != "weather_station_weather-mast" {
			t.Fatalf("unexpected device identifiers: %+v", payload.Device.Identifiers)
		}
		seen[msg.Topic] = payload
	}

	tempCfg, ok := seen["homeassistant/sensor/weather-mast/temperature/config"]
	if !ok {
		t.Fatal("missing temperature discovery config")
	}
	if tempCfg.DeviceClass != "temperature" || tempCfg.UnitOfMeasurement != "°C" || tempCfg.StateTopic != "weather-station/weather-mast/state/temperature" {
		t.Fatalf("unexpected temperature config: %+v", tempCfg)
	}

	windAngleCfg, ok := seen["homeassistant/sensor/weather-mast/wind_angle/config"]
	if !ok {
		t.Fatal("missing wind_angle discovery config")
	}
	if windAngleCfg.DeviceClass != "" || windAngleCfg.UnitOfMeasurement != "°" {
		t.Fatalf("unexpected wind_angle config: %+v", windAngleCfg)
	}

	pm25Cfg, ok := seen["homeassistant/sensor/weather-mast/pm2_5/config"]
	if !ok {
		t.Fatal("missing pm2_5 discovery config")
	}
	if pm25Cfg.DeviceClass != "pm25" || pm25Cfg.UnitOfMeasurement != "µg/m³" {
		t.Fatalf("unexpected pm2_5 config: %+v", pm25Cfg)
	}
}

func TestBuildStateMessages(t *testing.T) {
	cfg := mqttgw.Config{
		TopicPrefix: "weather-station",
		QoS:         1,
	}

	reading := Reading{
		NodeID:      "mast 1",
		Timestamp:   time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
		Temperature: float32Ptr(21.5),
		Humidity:    float32Ptr(60),
		PM2_5:       int32Ptr(12),
	}

	msgs := buildStateMessages(cfg, reading)
	if len(msgs) != 3 {
		t.Fatalf("len(msgs) = %d, want 3 (only non-nil fields)", len(msgs))
	}

	got := make(map[string]string, len(msgs))
	for _, msg := range msgs {
		if !msg.Retain {
			t.Fatalf("state message %q must be retained", msg.Topic)
		}
		got[msg.Topic] = string(msg.Payload)
	}

	want := map[string]string{
		"weather-station/mast_1/state/temperature": "21.50",
		"weather-station/mast_1/state/humidity":    "60.00",
		"weather-station/mast_1/state/pm2_5":       "12",
	}
	for topic, wantVal := range want {
		if got[topic] != wantVal {
			t.Fatalf("topic %q payload = %q, want %q", topic, got[topic], wantVal)
		}
	}
}

func TestCoalesceBatch(t *testing.T) {
	t0 := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(1 * time.Minute)
	t2 := t0.Add(2 * time.Minute)

	testCases := []struct {
		name          string
		readings      []Reading
		lastPublished map[string]time.Time
		check         func(t *testing.T, got []Reading)
	}{
		{
			name: "merges partial pm and climate chronologically",
			readings: []Reading{
				{NodeID: "node-a", Timestamp: t2, Temperature: float32Ptr(22.0)},
				{NodeID: "node-a", Timestamp: t1, Temperature: float32Ptr(20.0), PM2_5: int32Ptr(15)},
			},
			lastPublished: map[string]time.Time{},
			check: func(t *testing.T, got []Reading) {
				if len(got) != 1 {
					t.Fatalf("len(got) = %d, want 1", len(got))
				}
				if got[0].Temperature == nil || *got[0].Temperature != 22.0 {
					t.Fatalf("Temperature = %v, want 22.0", got[0].Temperature)
				}
				if got[0].PM2_5 == nil || *got[0].PM2_5 != 15 {
					t.Fatalf("PM2_5 = %v, want 15", got[0].PM2_5)
				}
				if !got[0].Timestamp.Equal(t2) {
					t.Fatalf("Timestamp = %v, want %v", got[0].Timestamp, t2)
				}
			},
		},
		{
			name: "filters stale backfill older than lastPublished",
			readings: []Reading{
				{NodeID: "node-a", Timestamp: t0, Temperature: float32Ptr(10.0)},
				{NodeID: "node-a", Timestamp: t2, Temperature: float32Ptr(23.0)},
			},
			lastPublished: map[string]time.Time{"node-a": t1},
			check: func(t *testing.T, got []Reading) {
				if len(got) != 1 {
					t.Fatalf("len(got) = %d, want 1", len(got))
				}
				if *got[0].Temperature != 23.0 {
					t.Fatalf("Temperature = %v, want 23.0", *got[0].Temperature)
				}
			},
		},
		{
			name: "drops batch when all readings are stale",
			readings: []Reading{
				{NodeID: "node-a", Timestamp: t0, Temperature: float32Ptr(10.0)},
			},
			lastPublished: map[string]time.Time{"node-a": t1},
			check: func(t *testing.T, got []Reading) {
				if len(got) != 0 {
					t.Fatalf("len(got) = %d, want 0", len(got))
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := coalesceBatch(tc.readings, tc.lastPublished)
			tc.check(t, got)
		})
	}
}
