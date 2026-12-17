package http

import (
	"testing"
	"time"
)

func TestNewConfig(t *testing.T) {
	tests := []struct {
		name         string
		address      string
		writeTimeout string
		want         Config
		wantErr      bool
	}{
		{
			name: "default",
			want: Config{Address: defaultAddress, WriteTimeout: defaultWriteTimeout},
		},
		{
			name:         "override address and write timeout",
			address:      "127.0.0.1:9000",
			writeTimeout: "20s",
			want:         Config{Address: "127.0.0.1:9000", WriteTimeout: 20 * time.Second},
		},
		{
			name:         "invalid write timeout format",
			writeTimeout: "not-a-duration",
			wantErr:      true,
		},
		{
			name:         "non-positive write timeout",
			writeTimeout: "0s",
			wantErr:      true,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("HTTP_ADDRESS", testCase.address)
			t.Setenv("HTTP_WRITE_TIMEOUT", testCase.writeTimeout)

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
				t.Errorf("NewConfig() = %+v, want %+v", got, testCase.want)
			}
		})
	}
}
