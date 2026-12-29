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

// TestDashboardBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey is the unit
// half of dashboard's masked-write gate, shaped exactly like
// TestCountryBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey
// (setting_country_descriptor_test.go): it runs dashboardKitBackend's
// UpdateFields closure -- the same one Configure wires into the live
// resource -- against an httptest server that keeps the raw, undecoded PUT
// body, and asserts it carries exactly the field the mask named plus "key".
func TestDashboardBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey(t *testing.T) {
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

	backend := dashboardKitBackend(api)
	sdk := &settings.Dashboard{LayoutPreference: "auto"}
	if _, err := backend.UpdateFields(context.Background(), "default", sdk, "layout_preference"); err != nil {
		t.Fatalf("UpdateFields: %v", err)
	}

	want := map[string]bool{"key": true, "layout_preference": true}
	if len(body) != len(want) {
		t.Fatalf("PUT body has %d key(s) %v, want exactly %v", len(body), keysOf(body), want)
	}
	for name := range want {
		if _, ok := body[name]; !ok {
			t.Errorf("PUT body is missing %q; got %v", name, keysOf(body))
		}
	}
}

func TestDashboardWidgetsSendTheManualLayout(t *testing.T) {
	var body struct {
		LayoutPreference string `json:"layout_preference"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.109"}}`))
			return
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Errorf("decode the body: %v", err)
		}
		_, _ = w.Write([]byte(`{"data":[{"key":"dashboard"}]}`))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	sdk := &settings.Dashboard{Widgets: []settings.SettingDashboardWidgets{{Name: "cybersecure", Enabled: true}}}
	if _, err := dashboardKitBackend(api).UpdateFields(context.Background(), "default", sdk, "widgets"); err != nil {
		t.Fatalf("UpdateFields: %v", err)
	}
	if body.LayoutPreference != "manual" {
		t.Errorf("layout_preference = %q, want manual", body.LayoutPreference)
	}
}

// TestDashboardNestedSchemaHasExactlyItsAttributes guards
// dashboardNestedSchema's type assertion against a generator regression:
// "dashboard" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that.
func TestDashboardNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["dashboard"]; !ok {
		t.Fatal(`the generated setting schema has no "dashboard" attribute`)
	}
	nested := dashboardNestedSchema(ctx)
	if len(nested.Attributes) != 2 {
		t.Errorf("dashboard has %d attribute(s), want 2; update dashboardKitSpec and this count together",
			len(nested.Attributes))
	}
}
