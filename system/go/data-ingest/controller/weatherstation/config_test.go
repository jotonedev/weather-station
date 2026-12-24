package weatherstation

import (
	"testing"
)

func TestNewConfig(t *testing.T) {
	testCases := []struct {
		name    string
		envVal  string
		setEnv  bool
		want    float64
		wantErr bool
	}{
		{
			name:   "unset defaults to zero",
			setEnv: false,
			want:   0,
		},
		{
			name:   "empty string defaults to zero",
			setEnv: true,
			envVal: "   ",
			want:   0,
		},
		{
			name:   "positive offset",
			setEnv: true,
			envVal: "59",
			want:   59,
		},
		{
			name:   "negative fractional offset",
			setEnv: true,
			envVal: " -301.5 ",
			want:   -301.5,
		},
		{
			name:    "invalid string returns error",
			setEnv:  true,
			envVal:  "north",
			wantErr: true,
		},
		{
			name:    "NaN returns error",
			setEnv:  true,
			envVal:  "NaN",
			wantErr: true,
		},
		{
			name:    "Inf returns error",
			setEnv:  true,
			envVal:  "+Inf",
			wantErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.setEnv {
				t.Setenv("WIND_ANGLE_OFFSET_DEG", testCase.envVal)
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
			if got.WindAngleOffsetDeg != testCase.want {
				t.Fatalf("NewConfig().WindAngleOffsetDeg = %v, want %v", got.WindAngleOffsetDeg, testCase.want)
			}
		})
	}
}
