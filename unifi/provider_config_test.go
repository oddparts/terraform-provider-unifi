package unifi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// configureProvider configures the provider and returns its errors as text.
func configureProvider(t *testing.T, set map[string]any) string {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	typ, _ := schemas.Provider.ValueType().(tftypes.Object)
	resp, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{
		Config: dynamicValue(t, typ, tfValue(t, typ, set)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return protoErrorText(resp.Diagnostics)
}

func TestExplicitFalseBeatsTheEnvironment(t *testing.T) {
	var requests atomic.Int32
	controller := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.101"}}`))
	}))
	t.Cleanup(controller.Close)
	config := func(extra map[string]any) map[string]any {
		return merged(map[string]any{"api_url": controller.URL, "api_key": "test-key"}, extra)
	}

	t.Setenv("UNIFI_INSECURE", "true")
	if got := configureProvider(t, config(nil)); got != "" || requests.Swap(0) == 0 {
		t.Errorf("UNIFI_INSECURE = true does not apply to an unset allow_insecure: %s", got)
	}
	if configureProvider(t, config(map[string]any{"allow_insecure": false})); requests.Load() != 0 {
		t.Error("allow_insecure = false talks to a controller with an unknown certificate")
	}

	// Without an API key the cloud connector fails before any request.
	t.Setenv("UNIFI_CLOUD_CONNECTOR", "true")
	t.Setenv("UNIFI_API_KEY", "")
	t.Setenv("UNIFI_API", "")
	if got := configureProvider(t, nil); !strings.Contains(got, "Cloud Connector") {
		t.Errorf("UNIFI_CLOUD_CONNECTOR = true does not apply to an unset cloud_connector: %q", got)
	}
	if got := configureProvider(t, map[string]any{"cloud_connector": false}); strings.Contains(got, "Cloud Connector") {
		t.Errorf("cloud_connector = false still uses the cloud connector: %q", got)
	}
}
