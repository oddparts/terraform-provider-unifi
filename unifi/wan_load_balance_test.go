package unifi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	ui "oddparts.dev/go-unifi/unifi"
)

// wanCreateController reports version and records the body of every
// networkconf create, answering each with the body echoed back.
func wanCreateController(t *testing.T, version string, bodies *[]map[string]any) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"` + version + `"}}`))
			return
		}
		if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/rest/networkconf") {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(req.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("decode the create body: %v", err)
		}
		*bodies = append(*bodies, body)
		body["_id"] = "wan-1"
		echo, _ := json.Marshal(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": []any{body}})
		_, _ = w.Write(echo)
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api
}

func TestWANCreateSendsALoadBalanceTypeOnlyWhereRequired(t *testing.T) {
	weighted := "weighted"
	tests := []struct {
		name    string
		version string
		set     *string
		want    any // nil: the key is absent
	}{
		{"11 unset is sent as failover-only", "11.1.61", nil, wanProviderLoadBalanceType},
		{"11 keeps the type the configuration set", "11.1.61", &weighted, "weighted"},
		{"10.6 unset stays unset", "10.6.109", nil, nil},
		{"10.6 keeps the type the configuration set", "10.6.109", &weighted, "weighted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var bodies []map[string]any
			backend := wanKitBackend(wanCreateController(t, tt.version, &bodies))
			name := "tf-wan"
			in := &ui.Network{Name: &name, Purpose: ui.PurposeWAN, WANLoadBalanceType: tt.set}
			created, err := backend.CreateFields(context.Background(), "default", in)
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if len(bodies) != 1 {
				t.Fatalf("%d creates sent, want 1", len(bodies))
			}
			got, present := bodies[0]["wan_load_balance_type"]
			switch {
			case tt.want == nil && present:
				t.Fatalf("wan_load_balance_type sent as %v, want it absent", got)
			case tt.want != nil && got != tt.want:
				t.Fatalf("wan_load_balance_type sent as %v, want %v", got, tt.want)
			}
			if _, sent := bodies[0]["wan_load_balance_weight"]; sent {
				t.Error("wan_load_balance_weight sent; the provider's choice carries no weight")
			}
			if in.WANLoadBalanceType != tt.set {
				t.Error("the caller's network was modified")
			}
			if created.ID != "wan-1" {
				t.Errorf("created id %q, want wan-1", created.ID)
			}
		})
	}
}

// The provider's choice has to be a value the controller's definitions accept.
func TestWANProviderLoadBalanceTypeIsAControllerValue(t *testing.T) {
	if !slices.Contains(ui.NetworkWANLoadBalanceTypeValues, wanProviderLoadBalanceType) {
		t.Fatalf("%q is not among the controller's values %v",
			wanProviderLoadBalanceType, ui.NetworkWANLoadBalanceTypeValues)
	}
}

func TestWANRequiresLoadBalanceTypeFollowsTheRelease(t *testing.T) {
	for version, want := range map[string]bool{"10.6.109": false, "11.1.61": true} {
		if got := wanRequiresLoadBalanceType(version); got != want {
			t.Errorf("wanRequiresLoadBalanceType(%q) = %t, want %t", version, got, want)
		}
	}
}
