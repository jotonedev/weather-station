package metrics

import "testing"

func TestIsActive(t *testing.T) {
	healthy := int32(0x07) // AHT20, BMP180, and rain calibrated with no jam or PMS errors.
	for _, fault := range sensorFaults {
		if IsActive(fault, healthy) {
			t.Errorf("IsActive(%q, 0x07) = true, want false", fault.Name)
		}
	}

	allFaults := int32(0x78) // Every OK bit clear and every fault bit set.
	for _, fault := range sensorFaults {
		if !IsActive(fault, allFaults) {
			t.Errorf("IsActive(%q, 0x78) = false, want true", fault.Name)
		}
	}

	// 0x49 has the AHT20 OK bit, rain jam bit, and PM fault bit set, the BMP180 and
	// rain calibration OK bits clear, and the PMS fault bits clear.
	mixed := int32(0x49)
	wantActive := map[string]bool{
		"aht20": false, "bmp180": true, "rain_calibration": true,
		"rain_jam": true, "pms_timeout": false, "pms_error": false, "pm_fault": true,
	}
	for _, fault := range sensorFaults {
		if got := IsActive(fault, mixed); got != wantActive[fault.Name] {
			t.Errorf("IsActive(%q, 0x49) = %v, want %v", fault.Name, got, wantActive[fault.Name])
		}
	}
}
