package unifi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestNetworkOptimizationBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey is
// the unit half of network_optimization's masked-write gate, shaped exactly
// like TestMgmtBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey
// (setting_mgmt_descriptor_test.go): it runs
// networkOptimizationKitBackend's UpdateFields closure -- the same one
// Configure wires into the live resource -- against an httptest server that
// keeps the raw, undecoded PUT body, and asserts it carries exactly the
// field the mask named plus "key".
func TestNetworkOptimizationBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey(t *testing.T) {
	var body map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/proxy/network/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
			return
		}
		raw, _ := io.ReadAll(req.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("the provider sent a body that is not an object: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(append(append([]byte(`{"data":[`), raw...), []byte(`]}`)...))
	}))
	t.Cleanup(server.Close)

	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	backend := networkOptimizationKitBackend(api)
	sdk := &settings.NetworkOptimization{Enabled: true}
	if _, err := backend.UpdateFields(context.Background(), "default", sdk, "enabled"); err != nil {
		t.Fatalf("UpdateFields: %v", err)
	}

	want := map[string]bool{"key": true, "enabled": true}
	if len(body) != len(want) {
		t.Fatalf("PUT body has %d key(s) %v, want exactly %v", len(body), keysOf(body), want)
	}
	for name := range want {
		if _, ok := body[name]; !ok {
			t.Errorf("PUT body is missing %q; got %v", name, keysOf(body))
		}
	}
}

// TestNetworkOptimizationNestedSchemaHasExactlyItsAttributes guards
// networkOptimizationNestedSchema's type assertion against a generator
// regression: "network_optimization" moving off SingleNestedAttribute would
// panic every conformance test above instead of naming the actual problem,
// so this pins the shape ahead of that.
func TestNetworkOptimizationNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["network_optimization"]; !ok {
		t.Fatal(`the generated setting schema has no "network_optimization" attribute`)
	}
	nested := networkOptimizationNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("network_optimization has %d attribute(s), want 1; update "+
			"networkOptimizationKitSpec and this count together", len(nested.Attributes))
	}
}
