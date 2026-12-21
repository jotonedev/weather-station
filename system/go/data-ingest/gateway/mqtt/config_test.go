package mqtt

import (
	"os"
	"testing"
	"time"
)

func TestNewConfig(t *testing.T) {
	testCases := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "default disabled config",
			want: Config{
				Enabled:          false,
				ClientID:         defaultClientID,
				TopicPrefix:      defaultTopicPrefix,
				DiscoveryEnabled: defaultDiscoveryEnabled,
				DiscoveryPrefix:  defaultDiscoveryPrefix,
				QoS:              defaultQoS,
				PublishTimeout:   defaultPublishTimeout,
				KeepAlive:        defaultKeepAlive,
			},
		},
		{
			name: "valid enabled tcp config",
			env: map[string]string{
				"MQTT_ENABLED":           "true",
				"MQTT_BROKER_URL":        "tcp://rpi4.internal:1883",
				"MQTT_USERNAME":          "weather",
				"MQTT_PASSWORD":          "secret",
				"MQTT_CLIENT_ID":         "custom-client",
				"MQTT_TOPIC_PREFIX":      "/ws/outdoor/",
				"MQTT_DISCOVERY_ENABLED": "true",
				"MQTT_DISCOVERY_PREFIX":  "/ha/",
				"MQTT_QOS":               "0",
				"MQTT_PUBLISH_TIMEOUT":   "3s",
				"MQTT_KEEP_ALIVE":        "45s",
			},
			want: Config{
				Enabled:          true,
				BrokerURL:        "tcp://rpi4.internal:1883",
				Username:         "weather",
				Password:         "secret",
				ClientID:         "custom-client",
				TopicPrefix:      "ws/outdoor",
				DiscoveryEnabled: true,
				DiscoveryPrefix:  "ha",
				QoS:              0,
				PublishTimeout:   3 * time.Second,
				KeepAlive:        45 * time.Second,
			},
		},
		{
			name: "valid enabled mqtt scheme",
			env: map[string]string{
				"MQTT_ENABLED":    "true",
				"MQTT_BROKER_URL": "mqtt://rpi4.internal:1883",
			},
			want: Config{
				Enabled:          true,
				BrokerURL:        "mqtt://rpi4.internal:1883",
				ClientID:         defaultClientID,
				TopicPrefix:      defaultTopicPrefix,
				DiscoveryEnabled: defaultDiscoveryEnabled,
				DiscoveryPrefix:  defaultDiscoveryPrefix,
				QoS:              defaultQoS,
				PublishTimeout:   defaultPublishTimeout,
				KeepAlive:        defaultKeepAlive,
			},
		},
		{
			name: "missing broker url when enabled",
			env: map[string]string{
				"MQTT_ENABLED": "true",
			},
			wantErr: true,
		},
		{
			name: "invalid broker url scheme",
			env: map[string]string{
				"MQTT_ENABLED":    "true",
				"MQTT_BROKER_URL": "http://rpi4.internal:1883",
			},
			wantErr: true,
		},
		{
			name: "tls scheme rejected",
			env: map[string]string{
				"MQTT_ENABLED":    "true",
				"MQTT_BROKER_URL": "tls://rpi4.internal:8883",
			},
			wantErr: true,
		},
		{
			name: "empty host in broker url",
			env: map[string]string{
				"MQTT_ENABLED":    "true",
				"MQTT_BROKER_URL": "tcp://",
			},
			wantErr: true,
		},
		{
			name: "invalid enabled bool",
			env: map[string]string{
				"MQTT_ENABLED": "maybe",
			},
			wantErr: true,
		},
		{
			name: "invalid discovery enabled bool",
			env: map[string]string{
				"MQTT_DISCOVERY_ENABLED": "nope",
			},
			wantErr: true,
		},
		{
			name: "empty client id when enabled",
			env: map[string]string{
				"MQTT_ENABLED":    "true",
				"MQTT_BROKER_URL": "tcp://rpi4.internal:1883",
				"MQTT_CLIENT_ID":  "   ",
			},
			wantErr: true,
		},
		{
			name: "invalid qos value",
			env: map[string]string{
				"MQTT_QOS": "2",
			},
			wantErr: true,
		},
		{
			name: "invalid qos non-integer",
			env: map[string]string{
				"MQTT_QOS": "high",
			},
			wantErr: true,
		},
		{
			name: "invalid publish timeout",
			env: map[string]string{
				"MQTT_PUBLISH_TIMEOUT": "0s",
			},
			wantErr: true,
		},
		{
			name: "keep alive too large",
			env: map[string]string{
				"MQTT_KEEP_ALIVE": "70000s",
			},
			wantErr: true,
		},
		{
			name: "keep alive fractional seconds",
			env: map[string]string{
				"MQTT_KEEP_ALIVE": "1500ms",
			},
			wantErr: true,
		},
		{
			name: "wildcard in topic prefix",
			env: map[string]string{
				"MQTT_TOPIC_PREFIX": "weather/+/data",
			},
			wantErr: true,
		},
		{
			name: "wildcard in discovery prefix",
			env: map[string]string{
				"MQTT_DISCOVERY_PREFIX": "homeassistant/#",
			},
			wantErr: true,
		},
		{
			name: "empty discovery prefix allowed when discovery disabled",
			env: map[string]string{
				"MQTT_DISCOVERY_ENABLED": "false",
				"MQTT_DISCOVERY_PREFIX":  "",
			},
			want: Config{
				Enabled:          false,
				ClientID:         defaultClientID,
				TopicPrefix:      defaultTopicPrefix,
				DiscoveryEnabled: false,
				DiscoveryPrefix:  "",
				QoS:              defaultQoS,
				PublishTimeout:   defaultPublishTimeout,
				KeepAlive:        defaultKeepAlive,
			},
		},
	}

	envKeys := []string{
		"MQTT_ENABLED",
		"MQTT_BROKER_URL",
		"MQTT_USERNAME",
		"MQTT_PASSWORD",
		"MQTT_CLIENT_ID",
		"MQTT_TOPIC_PREFIX",
		"MQTT_DISCOVERY_ENABLED",
		"MQTT_DISCOVERY_PREFIX",
		"MQTT_QOS",
		"MQTT_PUBLISH_TIMEOUT",
		"MQTT_KEEP_ALIVE",
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			for _, key := range envKeys {
				t.Setenv(key, "")
				if err := os.Unsetenv(key); err != nil {
					t.Fatalf("os.Unsetenv(%q) unexpected error = %v", key, err)
				}
			}
			for key, value := range testCase.env {
				t.Setenv(key, value)
			}

			got, err := NewConfig()
			if testCase.wantErr {
				if err == nil {
					t.Fatal("NewConfig() want error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("NewConfig() unexpected error = %v", err)
			}
			if got != testCase.want {
				t.Fatalf("NewConfig() = %+v, want %+v", got, testCase.want)
			}
		})
	}
}
