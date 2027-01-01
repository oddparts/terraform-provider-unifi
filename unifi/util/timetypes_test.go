package util

import (
	"testing"
	"time"
)

func TestDurationRoundTrip(t *testing.T) {
	d := DurationValue(86400, time.Second)
	if got := DurationUnits(d, time.Second); got != 86400 {
		t.Fatalf("seconds round trip = %d, want 86400", got)
	}
	if got := d.ValueString(); got != "24h0m0s" {
		t.Fatalf("string form = %q, want 24h0m0s", got)
	}

	// minutes unit (e.g. wlan schedule duration)
	m := DurationValue(90, time.Minute)
	if got := DurationUnits(m, time.Minute); got != 90 {
		t.Fatalf("minutes round trip = %d, want 90", got)
	}

	if !DurationPtrValue(nil, time.Second).IsNull() {
		t.Fatal("nil pointer should be null")
	}
	if DurationUnitsPtr(DurationValue(5, time.Second), time.Second) == nil {
		t.Fatal("known value pointer should be non-nil")
	}
}

func TestSetDurationField(t *testing.T) {
	state := map[string]any{
		"ttl":    int64(300),
		"absent": nil,
	}
	SetDurationField(state, "ttl", time.Second)
	SetDurationField(state, "absent", time.Second)
	SetDurationField(state, "missing", time.Second)

	if got := state["ttl"]; got != "5m0s" {
		t.Fatalf("ttl = %v, want 5m0s", got)
	}
	if got := state["absent"]; got != nil {
		t.Fatalf("absent = %v, want nil", got)
	}
	if _, ok := state["missing"]; ok {
		t.Fatal("missing key should not be added")
	}
}
