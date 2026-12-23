package weatherstation

import (
	"encoding/json"
	"time"
)

// Reading represents a raw weather station reading parsed from an incoming request.
type Reading struct {
	NodeID           string    `json:"node_id"`
	Timestamp        time.Time `json:"timestamp"`
	WindSpeed        *float32  `json:"wind_speed,omitempty"`
	WindGust         *float32  `json:"wind_gust,omitempty"`
	WindAngle        *float32  `json:"wind_angle,omitempty"`
	RawWindSpeed     *float32  `json:"raw_wind_speed,omitempty"`
	RawWindAngle     *float32  `json:"raw_wind_angle,omitempty"`
	Temperature      *float32  `json:"temperature,omitempty"`
	Humidity         *float32  `json:"humidity,omitempty"`
	Pressure         *float32  `json:"pressure,omitempty"`
	Rain1h           *float32  `json:"rain_1h,omitempty"`
	Rain24h          *float32  `json:"rain_24h,omitempty"`
	RainRate         *float32  `json:"rain_rate,omitempty"`
	PM1_0            *int32    `json:"pm1_0,omitempty"`
	PM2_5            *int32    `json:"pm2_5,omitempty"`
	PM10_0           *int32    `json:"pm10_0,omitempty"`
	AnemoStatus      *int32    `json:"anemo_status,omitempty"`
	AnemoAGC         *int32    `json:"anemo_agc,omitempty"`
	AnemoAGCVariance *int32    `json:"anemo_agc_variance,omitempty"`
	VaneStatus       *int32    `json:"vane_status,omitempty"`
	VaneAGC          *int32    `json:"vane_agc,omitempty"`
	VaneAGCVariance  *int32    `json:"vane_agc_variance,omitempty"`
	RainStatus       *int32    `json:"rain_status,omitempty"`
	RainAGC          *int32    `json:"rain_agc,omitempty"`
	RainAGCVariance  *int32    `json:"rain_agc_variance,omitempty"`
	HealthFlags      *int32    `json:"health_flags,omitempty"`
	ResetReason      *int32    `json:"reset_reason,omitempty"`
	BootCount        *int32    `json:"boot_count,omitempty"`
	AckRSSI          *int32    `json:"ack_rssi,omitempty"`
	AckLQI           *int32    `json:"ack_lqi,omitempty"`
	RxRSSI           *int32    `json:"rx_rssi,omitempty"`
	RxLQI            *int32    `json:"rx_lqi,omitempty"`
	BufferDropped    *int32    `json:"buffer_dropped,omitempty"`
}

// UnmarshalJSON implements json.Unmarshaler to support aliases and boolean health fields.
func (r *Reading) UnmarshalJSON(data []byte) error {
	type Alias Reading
	aux := struct {
		*Alias
		AltTS                *time.Time `json:"ts"`
		AltRain1h            *float32   `json:"rain1h"`
		AltRain24h           *float32   `json:"rain24h"`
		AltPM1               *int32     `json:"pm1"`
		AltPM25              *int32     `json:"pm25"`
		AltPM10              *int32     `json:"pm10"`
		AhtOK                *bool      `json:"aht_ok"`
		BmpOK                *bool      `json:"bmp_ok"`
		RainCalibrated       *bool      `json:"rain_calibrated"`
		RainJammed           *bool      `json:"rain_jammed"`
		PmsTimeout           *bool      `json:"pms_timeout"`
		PmFault              *bool      `json:"pm_fault"`
		PmsHumidityInhibited *bool      `json:"pms_humidity_inhibited"`
	}{
		Alias: (*Alias)(r),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if r.Timestamp.IsZero() && aux.AltTS != nil {
		r.Timestamp = *aux.AltTS
	}
	if r.Rain1h == nil && aux.AltRain1h != nil {
		r.Rain1h = aux.AltRain1h
	}
	if r.Rain24h == nil && aux.AltRain24h != nil {
		r.Rain24h = aux.AltRain24h
	}
	if r.PM1_0 == nil && aux.AltPM1 != nil {
		r.PM1_0 = aux.AltPM1
	}
	if r.PM2_5 == nil && aux.AltPM25 != nil {
		r.PM2_5 = aux.AltPM25
	}
	if r.PM10_0 == nil && aux.AltPM10 != nil {
		r.PM10_0 = aux.AltPM10
	}
	if r.HealthFlags == nil {
		boolFlags := []struct {
			flag *bool
			bit  int32
		}{
			{aux.AhtOK, 1 << 0},
			{aux.BmpOK, 1 << 1},
			{aux.RainCalibrated, 1 << 2},
			{aux.RainJammed, 1 << 3},
			{aux.PmsTimeout, 1 << 4},
			{aux.PmFault, 1 << 6},
			{aux.PmsHumidityInhibited, 1 << 7},
		}
		var hasAny bool
		var mask int32
		for _, entry := range boolFlags {
			if entry.flag != nil {
				hasAny = true
				if *entry.flag {
					mask |= entry.bit
				}
			}
		}
		if hasAny {
			r.HealthFlags = &mask
		}
	}
	return nil
}
