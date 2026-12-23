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
	// Bit 5 is reserved (formerly undocumented pms_error flag).
	HealthFlagPmFault              int32 = 1 << 6
	HealthFlagPmsHumidityInhibited int32 = 1 << 7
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

// sensorFaults lists the known sensor faults with their health_flags bits.
var sensorFaults = [...]SensorFault{
	{Name: "aht20", Mask: HealthFlagAhtOk, ActiveWhenClear: true},
	{Name: "bmp180", Mask: HealthFlagBmpOk, ActiveWhenClear: true},
	{Name: "rain_calibration", Mask: HealthFlagRainCalibrated, ActiveWhenClear: true},
	{Name: "rain_jam", Mask: HealthFlagRainJammed, ActiveWhenClear: false},
	{Name: "pms_timeout", Mask: HealthFlagPmsTimeout, ActiveWhenClear: false},
	{Name: "pm_fault", Mask: HealthFlagPmFault, ActiveWhenClear: false},
}

// SensorFaults returns the known sensor faults.
func SensorFaults() []SensorFault {
	faults := make([]SensorFault, len(sensorFaults))
	copy(faults, sensorFaults[:])
	return faults
}

// IsActive reports whether a sensor fault is active for a health flag bitmask.
func IsActive(fault SensorFault, flags int32) bool {
	active := flags&fault.Mask != 0
	if fault.ActiveWhenClear {
		active = !active
	}
	return active
}
