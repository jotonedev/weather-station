package mqtt

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultClientID         = "weather-station-data-ingest"
	defaultTopicPrefix      = "weather-station"
	defaultDiscoveryEnabled = true
	defaultDiscoveryPrefix  = "homeassistant"
	defaultQoS              = 1
	defaultPublishTimeout   = 5 * time.Second
	defaultKeepAlive        = 30 * time.Second
	minKeepAlive            = time.Second
	maxKeepAlive            = time.Duration(math.MaxUint16) * time.Second
)

// Config holds MQTT publisher settings loaded from environment variables.
type Config struct {
	Enabled          bool
	BrokerURL        string
	Username         string
	Password         string
	ClientID         string
	TopicPrefix      string
	DiscoveryEnabled bool
	DiscoveryPrefix  string
	QoS              byte
	PublishTimeout   time.Duration
	KeepAlive        time.Duration
}

// AvailabilityTopic returns the retained availability topic for this publisher.
func (c Config) AvailabilityTopic() string {
	return c.TopicPrefix + "/availability"
}

// NewConfig reads and validates MQTT_* environment variables.
func NewConfig() (Config, error) {
	cfg := Config{
		ClientID:         defaultClientID,
		TopicPrefix:      defaultTopicPrefix,
		DiscoveryEnabled: defaultDiscoveryEnabled,
		DiscoveryPrefix:  defaultDiscoveryPrefix,
		QoS:              defaultQoS,
		PublishTimeout:   defaultPublishTimeout,
		KeepAlive:        defaultKeepAlive,
	}

	enabled, err := parseOptionalBool("MQTT_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	cfg.Enabled = enabled

	discoveryEnabled, err := parseOptionalBool("MQTT_DISCOVERY_ENABLED", defaultDiscoveryEnabled)
	if err != nil {
		return Config{}, err
	}
	cfg.DiscoveryEnabled = discoveryEnabled

	cfg.BrokerURL = strings.TrimSpace(os.Getenv("MQTT_BROKER_URL"))
	cfg.Username = os.Getenv("MQTT_USERNAME")
	cfg.Password = os.Getenv("MQTT_PASSWORD")

	if rawClientID, ok := os.LookupEnv("MQTT_CLIENT_ID"); ok {
		cfg.ClientID = strings.TrimSpace(rawClientID)
	}

	if rawPrefix, ok := os.LookupEnv("MQTT_TOPIC_PREFIX"); ok {
		cfg.TopicPrefix = strings.Trim(strings.TrimSpace(rawPrefix), "/")
	}

	if rawDiscPrefix, ok := os.LookupEnv("MQTT_DISCOVERY_PREFIX"); ok {
		cfg.DiscoveryPrefix = strings.Trim(strings.TrimSpace(rawDiscPrefix), "/")
	}

	if rawQoS := strings.TrimSpace(os.Getenv("MQTT_QOS")); rawQoS != "" {
		parsedQoS, parseErr := strconv.Atoi(rawQoS)
		if parseErr != nil || (parsedQoS != 0 && parsedQoS != 1) {
			return Config{}, fmt.Errorf("invalid MQTT_QOS %q: must be 0 or 1", rawQoS)
		}
		cfg.QoS = byte(parsedQoS)
	}

	publishTimeout, err := parseOptionalDuration("MQTT_PUBLISH_TIMEOUT", defaultPublishTimeout)
	if err != nil {
		return Config{}, err
	}
	cfg.PublishTimeout = publishTimeout

	keepAlive, err := parseOptionalDuration("MQTT_KEEP_ALIVE", defaultKeepAlive)
	if err != nil {
		return Config{}, err
	}
	cfg.KeepAlive = keepAlive

	if err := validateConfig(cfg); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func validateConfig(cfg Config) error {
	if cfg.TopicPrefix == "" || strings.ContainsAny(cfg.TopicPrefix, "+#") {
		return fmt.Errorf("invalid MQTT_TOPIC_PREFIX %q: must be non-empty without wildcards", cfg.TopicPrefix)
	}

	if cfg.DiscoveryEnabled && (cfg.DiscoveryPrefix == "" || strings.ContainsAny(cfg.DiscoveryPrefix, "+#")) {
		return fmt.Errorf("invalid MQTT_DISCOVERY_PREFIX %q: must be non-empty without wildcards", cfg.DiscoveryPrefix)
	}

	if _, err := keepAliveSeconds(cfg.KeepAlive); err != nil {
		return err
	}

	if !cfg.Enabled {
		return nil
	}

	if cfg.ClientID == "" {
		return fmt.Errorf("invalid MQTT_CLIENT_ID %q: must be non-empty when MQTT_ENABLED is true", cfg.ClientID)
	}

	if _, err := parseBrokerURL(cfg.BrokerURL); err != nil {
		return err
	}

	return nil
}

// keepAliveSeconds validates that d is a whole number of seconds fitting in MQTT's uint16 keep-alive field.
func keepAliveSeconds(d time.Duration) (uint16, error) {
	if d < minKeepAlive || d > maxKeepAlive || d%time.Second != 0 {
		return 0, fmt.Errorf("invalid MQTT_KEEP_ALIVE %s: must be whole seconds between %s and %s", d, minKeepAlive, maxKeepAlive)
	}
	return uint16(d / time.Second), nil
}

func parseBrokerURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("MQTT_BROKER_URL is required when MQTT_ENABLED is true")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid MQTT_BROKER_URL %q: %w", raw, err)
	}
	switch parsed.Scheme {
	case "tcp", "mqtt":
	default:
		return nil, fmt.Errorf("invalid MQTT_BROKER_URL scheme %q: must be tcp or mqtt", parsed.Scheme)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("invalid MQTT_BROKER_URL %q: host is required", raw)
	}
	return parsed, nil
}

func parseOptionalBool(name string, defaultValue bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return defaultValue, nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return parsed, nil
}

func parseOptionalDuration(name string, defaultValue time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return defaultValue, nil
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be a positive duration", name, raw)
	}
	return parsed, nil
}
