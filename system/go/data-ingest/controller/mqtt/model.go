package mqtt

import "time"

// Reading holds the weather measurements forwarded to MQTT for a single node observation.
// Timestamp is retained strictly for internal monotonic ordering and stale backfill filtering.
type Reading struct {
	NodeID      string
	Timestamp   time.Time
	Temperature *float32
	Humidity    *float32
	Pressure    *float32
	WindSpeed   *float32
	WindGust    *float32
	WindAngle   *float32
	Rain1h      *float32
	Rain24h     *float32
	RainRate    *float32
	PM1_0       *int32
	PM2_5       *int32
	PM10_0      *int32
}

type discoveryDevice struct {
	Identifiers  []string `json:"identifiers" yaml:"identifiers"`
	Name         string   `json:"name" yaml:"name"`
	Manufacturer string   `json:"manufacturer" yaml:"manufacturer"`
	Model        string   `json:"model" yaml:"model"`
}

type discoveryConfig struct {
	Name              string          `json:"name" yaml:"name"`
	UniqueID          string          `json:"unique_id" yaml:"unique_id"`
	StateTopic        string          `json:"state_topic" yaml:"state_topic"`
	AvailabilityTopic string          `json:"availability_topic" yaml:"availability_topic"`
	DeviceClass       string          `json:"device_class,omitempty" yaml:"device_class,omitempty"`
	StateClass        string          `json:"state_class,omitempty" yaml:"state_class,omitempty"`
	UnitOfMeasurement string          `json:"unit_of_measurement,omitempty" yaml:"unit_of_measurement,omitempty"`
	Device            discoveryDevice `json:"device" yaml:"device"`
}
