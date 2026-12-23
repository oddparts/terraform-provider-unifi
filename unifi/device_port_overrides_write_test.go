package unifi

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/ubiquiti-community/go-unifi/unifi"
)

// TestWriteDeclaredPortOverridesSurvivesALaggingRead: ports naming different
// members keep their other members, even when reads never show a write.
func TestWriteDeclaredPortOverridesSurvivesALaggingRead(t *testing.T) {
	const deviceID = "dev1"
	const deviceMAC = "00:00:00:00:00:01"

	stored := map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto"},
		"2": {"port_idx": float64(2), "name": "desk", "poe_mode": "auto"},
	}

	var putCount int
	before := maps.Clone(stored)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			w.WriteHeader(http.StatusOK) // new-style API probe
			return
		case r.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"8.0.0"}}`))
			return
		case r.Method == http.MethodPut:
			putCount++
			var body struct {
				PortOverrides []map[string]any `json:"port_overrides"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode PUT body: %v", err)
			}
			// The real controller replaces the whole array with what it
			// receives -- the behaviour UpdateDevicePortOverrides exists to
			// compensate for -- so the fake reproduces that instead of
			// merging on the fake's side.
			next := make(map[string]map[string]any, len(body.PortOverrides))
			for _, entry := range body.PortOverrides {
				idx, _ := entry["port_idx"].(float64)
				next[strconv.Itoa(int(idx))] = entry
			}
			stored = next
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[]}`))
			return
		default:
			entries := make([]map[string]any, 0, len(stored))
			for _, k := range []string{"1", "2"} {
				if e, ok := before[k]; ok {
					entries = append(entries, e)
				}
			}
			device := map[string]any{
				"_id": deviceID, "mac": deviceMAC, "port_overrides": entries,
			}
			raw, _ := json.Marshal(map[string]any{
				"meta": map[string]any{"rc": "ok"},
				"data": []any{device},
			})
			_, _ = w.Write(raw)
		}
	}))
	defer srv.Close()

	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	declared := []declaredPortOverride{
		{Override: unifi.DevicePortOverrides{PortIDX: ptrInt64(1), Name: "renamed"}, Fields: []string{"name"}},
		{Override: unifi.DevicePortOverrides{PortIDX: ptrInt64(2), PoeMode: "off"}, Fields: []string{"poe_mode"}},
	}

	if _, err := writeDeclaredPortOverrides(context.Background(), client, "default",
		&unifi.Device{ID: deviceID, MAC: deviceMAC}, declared); err != nil {
		t.Fatalf("writeDeclaredPortOverrides: %v", err)
	}

	if putCount != 1 {
		t.Fatalf("PUT count = %d, want 1", putCount)
	}
	for idx, want := range map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "renamed", "poe_mode": "auto"},
		"2": {"port_idx": float64(2), "name": "desk", "poe_mode": "off"},
	} {
		if !maps.Equal(stored[idx], want) {
			t.Errorf("port %s = %v, want %v", idx, stored[idx], want)
		}
	}
}
