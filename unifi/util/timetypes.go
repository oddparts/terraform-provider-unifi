package util

import (
	"encoding/json"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
)

// This file bridges the UniFi API's integer duration fields (seconds, or
// occasionally minutes) and the schema's timetypes.GoDuration string type.

// DurationValue converts an integer count of unit into a GoDuration value
// (e.g. DurationValue(86400, time.Second) -> "24h0m0s").
func DurationValue(n int64, unit time.Duration) timetypes.GoDuration {
	return timetypes.NewGoDurationValue(time.Duration(n) * unit)
}

// DurationPtrValue is the *int64 form, mapping nil to a null GoDuration.
func DurationPtrValue(n *int64, unit time.Duration) timetypes.GoDuration {
	if n == nil {
		return timetypes.NewGoDurationNull()
	}
	return DurationValue(*n, unit)
}

// DurationUnits converts a GoDuration back to an integer count of unit for the
// API (e.g. DurationUnits(d, time.Second) -> whole seconds). Null/unknown -> 0.
//
// Conversion uses integer division and silently truncates any sub-unit
// remainder (e.g. `90s` -> `1` minute, `1500ms` -> `1` second). Schemas that
// accept user-provided durations should validate unit alignment up-front (see
// `validators.GoDurationMultipleOf`) so this truncation cannot lose user intent.
func DurationUnits(d timetypes.GoDuration, unit time.Duration) int64 {
	if d.IsNull() || d.IsUnknown() {
		return 0
	}
	dur, diags := d.ValueGoDuration()
	if diags.HasError() {
		return 0
	}
	return int64(dur / unit)
}

// DurationUnitsPtr is the *int64 form, mapping null/unknown to nil.
func DurationUnitsPtr(d timetypes.GoDuration, unit time.Duration) *int64 {
	if d.IsNull() || d.IsUnknown() {
		return nil
	}
	v := DurationUnits(d, unit)
	return &v
}

// SetDurationField converts obj[key] from an integer count of unit into a Go
// duration string. It is a no-op when the key is absent or null, so it is safe
// to call against state written before the field existed.
func SetDurationField(obj map[string]any, key string, unit time.Duration) {
	raw, ok := obj[key]
	if !ok || raw == nil {
		return
	}
	n, ok := jsonToInt64(raw)
	if !ok {
		return
	}
	obj[key] = (time.Duration(n) * unit).String()
}

func jsonToInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, true
		}
		if f, err := x.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(x), true
	case int64:
		return x, true
	}
	return 0, false
}
