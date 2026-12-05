// Package metrics defines the station health contract shared by metrics handlers.
package metrics

// Health flag bits follow the control-node firmware constants kHealthFlag* in
// mcu/lib/Weather/src/Weather.h.
const (
	HealthFlagAhtOk          int32 = 1 << 0
	HealthFlagBmpOk          int32 = 1 << 1
	HealthFlagRainCalibrated int32 = 1 << 2
	HealthFlagRainJammed     int32 = 1 << 3
	HealthFlagPmsTimeout     int32 = 1 << 4
	HealthFlagPmsError       int32 = 1 << 5
)

// SensorFault describes one sensor fault exported from the health_flags bitmask.
type SensorFault struct {
	// Name is the Prometheus fault label value.
	Name string
	// Mask is the health_flags bit for the fault.
	Mask int32
	// ActiveWhenClear marks the fault active while its OK bit is clear.
	ActiveWhenClear bool
}

// SensorFaults lists the known sensor faults with their health_flags bits.
var SensorFaults = []SensorFault{
	{Name: "aht20", Mask: HealthFlagAhtOk, ActiveWhenClear: true},
	{Name: "bmp180", Mask: HealthFlagBmpOk, ActiveWhenClear: true},
	{Name: "rain_calibration", Mask: HealthFlagRainCalibrated, ActiveWhenClear: true},
	{Name: "rain_jam", Mask: HealthFlagRainJammed, ActiveWhenClear: false},
	{Name: "pms_timeout", Mask: HealthFlagPmsTimeout, ActiveWhenClear: false},
	{Name: "pms_error", Mask: HealthFlagPmsError, ActiveWhenClear: false},
}

// IsActive reports whether a sensor fault is active for a health flag bitmask.
func IsActive(fault SensorFault, flags int32) bool {
	active := flags&fault.Mask != 0
	if fault.ActiveWhenClear {
		active = !active
	}
	return active
}

// ActiveFaults returns the names of sensor faults active for a flag bitmask.
// A nil bitmask has no known faults.
func ActiveFaults(flags *int32) []string {
	if flags == nil {
		return nil
	}
	active := make([]string, 0, len(SensorFaults))
	for _, fault := range SensorFaults {
		if IsActive(fault, *flags) {
			active = append(active, fault.Name)
		}
	}
	return active
}
