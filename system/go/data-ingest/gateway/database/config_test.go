package database

import (
	"testing"
)

func TestNewConfig(t *testing.T) {
	testCases := []struct {
		name    string
		setEnv  bool
		raw     string
		want    bool
		wantErr bool
	}{
		{
			name:   "unset defaults to false",
			setEnv: false,
			want:   false,
		},
		{
			name:   "whitespace defaults to false",
			setEnv: true,
			raw:    "   ",
			want:   false,
		},
		{
			name:   "true enables maintenance mode",
			setEnv: true,
			raw:    "true",
			want:   true,
		},
		{
			name:   "1 enables maintenance mode",
			setEnv: true,
			raw:    " 1 ",
			want:   true,
		},
		{
			name:   "false disables maintenance mode",
			setEnv: true,
			raw:    "false",
			want:   false,
		},
		{
			name:    "invalid value returns error",
			setEnv:  true,
			raw:     "not-a-bool",
			wantErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.setEnv {
				t.Setenv("MAINTENANCE_MODE", testCase.raw)
			} else {
				t.Setenv("MAINTENANCE_MODE", "")
			}

			cfg, err := NewConfig()
			if testCase.wantErr {
				if err == nil {
					t.Fatal("NewConfig() want error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("NewConfig() unexpected error = %v", err)
			}
			if cfg.MaintenanceMode != testCase.want {
				t.Fatalf("NewConfig().MaintenanceMode = %v, want %v", cfg.MaintenanceMode, testCase.want)
			}
		})
	}
}
