package mqtt

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	mqttgw "weather-station/data-ingest/gateway/mqtt"
)

type sensorSpec struct {
	key         string
	name        string
	deviceClass string
	stateClass  string
	unit        string
	formatValue func(Reading) (string, bool)
}

var sensorSpecs = []sensorSpec{
	{
		key:         "temperature",
		name:        "Temperature",
		deviceClass: "temperature",
		stateClass:  "measurement",
		unit:        "°C",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.Temperature) },
	},
	{
		key:         "humidity",
		name:        "Humidity",
		deviceClass: "humidity",
		stateClass:  "measurement",
		unit:        "%",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.Humidity) },
	},
	{
		key:         "pressure",
		name:        "Atmospheric Pressure",
		deviceClass: "pressure",
		stateClass:  "measurement",
		unit:        "hPa",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.Pressure) },
	},
	{
		key:         "wind_speed",
		name:        "Wind Speed",
		deviceClass: "wind_speed",
		stateClass:  "measurement",
		unit:        "m/s",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.WindSpeed) },
	},
	{
		key:         "wind_gust",
		name:        "Wind Gust",
		deviceClass: "wind_speed",
		stateClass:  "measurement",
		unit:        "m/s",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.WindGust) },
	},
	{
		key:         "wind_angle",
		name:        "Wind Direction",
		stateClass:  "measurement",
		unit:        "°",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.WindAngle) },
	},
	{
		key:         "rain_1h",
		name:        "Rainfall 1h",
		deviceClass: "precipitation",
		stateClass:  "measurement",
		unit:        "mm",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.Rain1h) },
	},
	{
		key:         "rain_24h",
		name:        "Rainfall 24h",
		deviceClass: "precipitation",
		stateClass:  "measurement",
		unit:        "mm",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.Rain24h) },
	},
	{
		key:         "rain_rate",
		name:        "Rain Rate",
		deviceClass: "precipitation_intensity",
		stateClass:  "measurement",
		unit:        "mm/h",
		formatValue: func(r Reading) (string, bool) { return formatFloat32(r.RainRate) },
	},
	{
		key:         "pm1_0",
		name:        "PM1.0",
		deviceClass: "pm1",
		stateClass:  "measurement",
		unit:        "µg/m³",
		formatValue: func(r Reading) (string, bool) { return formatInt32(r.PM1_0) },
	},
	{
		key:         "pm2_5",
		name:        "PM2.5",
		deviceClass: "pm25",
		stateClass:  "measurement",
		unit:        "µg/m³",
		formatValue: func(r Reading) (string, bool) { return formatInt32(r.PM2_5) },
	},
	{
		key:         "pm10_0",
		name:        "PM10",
		deviceClass: "pm10",
		stateClass:  "measurement",
		unit:        "µg/m³",
		formatValue: func(r Reading) (string, bool) { return formatInt32(r.PM10_0) },
	},
}

func formatFloat32(v *float32) (string, bool) {
	if v == nil {
		return "", false
	}
	return strconv.FormatFloat(float64(*v), 'f', 2, 32), true
}

func formatInt32(v *int32) (string, bool) {
	if v == nil {
		return "", false
	}
	return strconv.FormatInt(int64(*v), 10), true
}

// sanitizeID replaces characters outside [a-zA-Z0-9_-] with underscores for MQTT topics and unique IDs.
func sanitizeID(nodeID string) string {
	trimmed := strings.TrimSpace(nodeID)
	if trimmed == "" {
		return "unknown"
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func stateTopic(cfg mqttgw.Config, sanitizedNode, key string) string {
	return cfg.TopicPrefix + "/" + sanitizedNode + "/state/" + key
}

func buildDiscoveryMessages(cfg mqttgw.Config, nodeID string) ([]mqttgw.Message, error) {
	sanitized := sanitizeID(nodeID)
	deviceID := "weather_station_" + sanitized
	device := discoveryDevice{
		Identifiers:  []string{deviceID},
		Name:         fmt.Sprintf("Weather Station (%s)", nodeID),
		Manufacturer: "Oasi",
		Model:        "Weather Station",
	}
	availTopic := cfg.AvailabilityTopic()

	messages := make([]mqttgw.Message, 0, len(sensorSpecs))
	for _, spec := range sensorSpecs {
		payload := discoveryConfig{
			Name:              spec.name,
			UniqueID:          deviceID + "_" + spec.key,
			StateTopic:        stateTopic(cfg, sanitized, spec.key),
			AvailabilityTopic: availTopic,
			DeviceClass:       spec.deviceClass,
			StateClass:        spec.stateClass,
			UnitOfMeasurement: spec.unit,
			Device:            device,
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal discovery payload for %q: %w", spec.key, err)
		}
		messages = append(messages, mqttgw.Message{
			Topic:   cfg.DiscoveryPrefix + "/sensor/" + sanitized + "/" + spec.key + "/config",
			Payload: encoded,
			QoS:     cfg.QoS,
			Retain:  true,
		})
	}
	return messages, nil
}

func buildStateMessages(cfg mqttgw.Config, reading Reading) []mqttgw.Message {
	sanitized := sanitizeID(reading.NodeID)
	messages := make([]mqttgw.Message, 0, len(sensorSpecs))
	for _, spec := range sensorSpecs {
		value, ok := spec.formatValue(reading)
		if !ok {
			continue
		}
		messages = append(messages, mqttgw.Message{
			Topic:   stateTopic(cfg, sanitized, spec.key),
			Payload: []byte(value),
			QoS:     cfg.QoS,
			Retain:  true,
		})
	}
	return messages
}

// coalesceBatch groups readings by NodeID, drops samples older than lastPublished[nodeID],
// and merges non-nil fields chronologically so partial readings (such as PM pauses) stay intact.
func coalesceBatch(readings []Reading, lastPublished map[string]time.Time) []Reading {
	grouped := make(map[string][]Reading)
	for _, reading := range readings {
		if reading.NodeID == "" {
			continue
		}
		grouped[reading.NodeID] = append(grouped[reading.NodeID], reading)
	}

	nodeIDs := make([]string, 0, len(grouped))
	for nodeID := range grouped {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Strings(nodeIDs)

	result := make([]Reading, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		items := grouped[nodeID]
		sort.SliceStable(items, func(i, j int) bool {
			return items[i].Timestamp.Before(items[j].Timestamp)
		})

		last := lastPublished[nodeID]
		var merged Reading
		var hasAny bool
		for _, item := range items {
			if !item.Timestamp.IsZero() && !last.IsZero() && item.Timestamp.Before(last) {
				continue
			}
			if !hasAny {
				merged = cloneReading(item)
				hasAny = true
				continue
			}
			mergeReading(&merged, item)
		}
		if hasAny {
			result = append(result, merged)
		}
	}
	return result
}

func mergeReading(dst *Reading, src Reading) {
	if !src.Timestamp.IsZero() {
		dst.Timestamp = src.Timestamp
	}
	if src.Temperature != nil {
		dst.Temperature = cloneFloat32Ptr(src.Temperature)
	}
	if src.Humidity != nil {
		dst.Humidity = cloneFloat32Ptr(src.Humidity)
	}
	if src.Pressure != nil {
		dst.Pressure = cloneFloat32Ptr(src.Pressure)
	}
	if src.WindSpeed != nil {
		dst.WindSpeed = cloneFloat32Ptr(src.WindSpeed)
	}
	if src.WindGust != nil {
		dst.WindGust = cloneFloat32Ptr(src.WindGust)
	}
	if src.WindAngle != nil {
		dst.WindAngle = cloneFloat32Ptr(src.WindAngle)
	}
	if src.Rain1h != nil {
		dst.Rain1h = cloneFloat32Ptr(src.Rain1h)
	}
	if src.Rain24h != nil {
		dst.Rain24h = cloneFloat32Ptr(src.Rain24h)
	}
	if src.RainRate != nil {
		dst.RainRate = cloneFloat32Ptr(src.RainRate)
	}
	if src.PM1_0 != nil {
		dst.PM1_0 = cloneInt32Ptr(src.PM1_0)
	}
	if src.PM2_5 != nil {
		dst.PM2_5 = cloneInt32Ptr(src.PM2_5)
	}
	if src.PM10_0 != nil {
		dst.PM10_0 = cloneInt32Ptr(src.PM10_0)
	}
}

func cloneReading(r Reading) Reading {
	return Reading{
		NodeID:      r.NodeID,
		Timestamp:   r.Timestamp,
		Temperature: cloneFloat32Ptr(r.Temperature),
		Humidity:    cloneFloat32Ptr(r.Humidity),
		Pressure:    cloneFloat32Ptr(r.Pressure),
		WindSpeed:   cloneFloat32Ptr(r.WindSpeed),
		WindGust:    cloneFloat32Ptr(r.WindGust),
		WindAngle:   cloneFloat32Ptr(r.WindAngle),
		Rain1h:      cloneFloat32Ptr(r.Rain1h),
		Rain24h:     cloneFloat32Ptr(r.Rain24h),
		RainRate:    cloneFloat32Ptr(r.RainRate),
		PM1_0:       cloneInt32Ptr(r.PM1_0),
		PM2_5:       cloneInt32Ptr(r.PM2_5),
		PM10_0:      cloneInt32Ptr(r.PM10_0),
	}
}

func cloneFloat32Ptr(v *float32) *float32 {
	if v == nil {
		return nil
	}
	copied := *v
	return &copied
}

func cloneInt32Ptr(v *int32) *int32 {
	if v == nil {
		return nil
	}
	copied := *v
	return &copied
}
