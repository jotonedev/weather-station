package metrics

import (
	"slices"
	"testing"
)

func TestActiveFaults(t *testing.T) {
	int32Ptr := func(value int32) *int32 { return &value }

	testCases := []struct {
		name  string
		flags *int32
		want  []string
	}{
		{name: "nil flags", flags: nil, want: nil},
		{name: "healthy sensors", flags: int32Ptr(0x07), want: []string{}},
		{name: "ok sensors with jam", flags: int32Ptr(0x09), want: []string{"bmp180", "rain_calibration", "rain_jam"}},
		{name: "all sensors faulty", flags: int32Ptr(0x00), want: []string{"aht20", "bmp180", "rain_calibration"}},
		{name: "jam and pms faults", flags: int32Ptr(0x3F), want: []string{"rain_jam", "pms_timeout", "pms_error"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := ActiveFaults(testCase.flags)
			if !slices.Equal(got, testCase.want) {
				t.Fatalf("ActiveFaults() = %q, want %q", got, testCase.want)
			}
		})
	}
}
