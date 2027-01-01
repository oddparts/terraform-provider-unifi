package unifi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	ui "oddparts.dev/go-unifi/unifi"
)

// configureProvider configures the provider and returns its errors as text.
func configureProvider(t *testing.T, set map[string]any) string {
	t.Helper()
	return configureProviderIn(t.Context(), t, set)
}

func configureProviderIn(ctx context.Context, t *testing.T, set map[string]any, opts ...ProviderOption) string {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(New(opts...))()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	typ, _ := schemas.Provider.ValueType().(tftypes.Object)
	resp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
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

// A value that is not known yet is no value left out, so the environment does
// not stand in for it: that could be another controller, or another login.
func TestUnknownConfigurationIsRefused(t *testing.T) {
	var requests atomic.Int32
	controller := func() string {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.101"}}`))
		}))
		t.Cleanup(server.Close)
		return server.URL
	}
	configured, environment := controller(), controller()
	for name, value := range map[string]string{
		"UNIFI_API": environment, "UNIFI_API_KEY": "environment-key", "UNIFI_USERNAME": "environment",
		"UNIFI_PASSWORD": "environment", "UNIFI_SITE": "environment", "UNIFI_INSECURE": "true",
		"UNIFI_CLOUD_CONNECTOR": "", "UNIFI_HARDWARE_ID": "environment",
	} {
		t.Setenv(name, value)
	}
	base := map[string]any{"api_url": configured, "api_key": "test-key", "allow_insecure": true}
	login := map[string]any{"api_url": configured, "username": "admin", "password": "test-password", "allow_insecure": true}
	unknown := func(name string, over map[string]any) map[string]any {
		return merged(over, map[string]any{name: tftypes.UnknownValue})
	}
	for name, tc := range map[string]struct {
		attribute string
		config    map[string]any
	}{
		"api_url":         {"api_url", unknown("api_url", base)},
		"api_key":         {"api_key", unknown("api_key", base)},
		"site":            {"site", unknown("site", base)},
		"allow_insecure":  {"allow_insecure", unknown("allow_insecure", base)},
		"cloud_connector": {"cloud_connector", unknown("cloud_connector", base)},
		"hardware_id":     {"hardware_id", unknown("hardware_id", merged(base, map[string]any{"cloud_connector": true}))},
		"username":        {"username", unknown("username", login)},
		"password":        {"password", unknown("password", login)},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "username" || name == "password" {
				t.Setenv("UNIFI_API_KEY", "")
			}
			got := configureProvider(t, tc.config)
			if !strings.Contains(got, "Unknown Provider Configuration") || !strings.Contains(got, tc.attribute) ||
				!strings.Contains(got, "-target") {
				t.Errorf("an unknown %s gives %q", tc.attribute, got)
			}
			if sent := requests.Swap(0); sent != 0 {
				t.Errorf("an unknown %s sent %d requests", tc.attribute, sent)
			}
		})
	}
	// What the provider does not use may stay unknown.
	for name, config := range map[string]map[string]any{
		"password beside an API key":            unknown("password", base),
		"hardware_id without a cloud connector": unknown("hardware_id", base),
	} {
		if got := configureProvider(t, config); got != "" {
			t.Errorf("an unknown %s gives %q", name, got)
		}
	}
}

func TestProviderLogsNoLogin(t *testing.T) {
	controller := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.101"}}`))
	}))
	t.Cleanup(controller.Close)
	origin := strings.TrimPrefix(controller.URL, "https://")
	for name, address := range map[string]string{
		"plain": controller.URL, "with a login": "https://url-user:url-secret@" + origin + "/?token=url-token",
		"broken": "https://url-user:url-secret@" + origin + "/%zz",
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			ctx := tflogtest.RootLogger(t.Context(), &log)
			configureProviderIn(ctx, t, map[string]any{
				"api_url": address, "api_key": "api-secret", "username": "login-user", "password": "login-secret", "allow_insecure": true,
			})
			for _, private := range []string{"login-user", "login-secret", "api-secret", "url-user", "url-secret", "url-token"} {
				if strings.Contains(log.String(), private) {
					t.Errorf("the log holds %s: %s", private, log.String())
				}
			}
			if name != "broken" && !strings.Contains(log.String(), origin) {
				t.Errorf("the log does not name the controller: %s", log.String())
			}
		})
	}
}

func TestUnknownCloudConnectorIgnoresLocalFields(t *testing.T) {
	got := configureProvider(t, map[string]any{
		"cloud_connector": tftypes.UnknownValue,
		"api_url":         tftypes.UnknownValue,
		"allow_insecure":  tftypes.UnknownValue,
		"username":        tftypes.UnknownValue,
		"password":        tftypes.UnknownValue,
	})
	if !strings.Contains(got, "cloud_connector") {
		t.Fatalf("got %q, want cloud_connector error", got)
	}
	for _, field := range []string{"api_url", "allow_insecure", "username", "password"} {
		if strings.Contains(got, field) {
			t.Errorf("unknown cloud_connector produced false-positive error for %s: %q", field, got)
		}
	}
}

func TestWithClientFactory(t *testing.T) {
	var seen *ui.Config
	var calls atomic.Int32
	sentinel := errors.New("factory sentinel")
	got := configureProviderIn(t.Context(), t, map[string]any{
		"api_url":        "https://controller.invalid",
		"api_key":        "test-key",
		"allow_insecure": true,
		"site":           "office",
	}, WithClientFactory(func(_ context.Context, cfg *ui.Config) (*ui.ApiClient, error) {
		calls.Add(1)
		seen = cfg
		return nil, sentinel
	}))
	if calls.Load() != 1 {
		t.Fatalf("factory called %d times, want 1", calls.Load())
	}
	if seen == nil || seen.BaseURL != "https://controller.invalid" || seen.APIKey != "test-key" || !seen.AllowInsecure {
		t.Fatalf("factory received unexpected config: %+v", seen)
	}
	if !strings.Contains(got, "factory sentinel") {
		t.Fatalf("got %q, want sentinel error", got)
	}

	p := New(WithClientFactory(func(context.Context, *ui.Config) (*ui.ApiClient, error) {
		return &ui.ApiClient{}, nil
	}))
	var schemaResp fwprovider.SchemaResponse
	p.Schema(t.Context(), fwprovider.SchemaRequest{}, &schemaResp)
	typ, ok := schemaResp.Schema.Type().TerraformType(t.Context()).(tftypes.Object)
	if !ok {
		t.Fatalf("schema terraform type = %T, want tftypes.Object", schemaResp.Schema.Type().TerraformType(t.Context()))
	}
	resp := &fwprovider.ConfigureResponse{}
	p.Configure(t.Context(), fwprovider.ConfigureRequest{Config: tfsdk.Config{
		Schema: schemaResp.Schema,
		Raw: tfValue(t, typ, map[string]any{
			"api_url": "https://controller.invalid",
			"api_key": "test-key",
		}),
	}}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Configure errored: %v", resp.Diagnostics)
	}
	client, ok := resp.ResourceData.(*Client)
	if !ok || client.ApiClient == nil || client.Site != "default" {
		t.Fatalf("ResourceData = %#v, want configured *Client", resp.ResourceData)
	}
}

// With a password the client first asks the bare address what it is.
func TestFailedProbeShowsNoLogin(t *testing.T) {
	controller := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(controller.Close)
	t.Setenv("UNIFI_API_KEY", "")
	host := strings.TrimPrefix(controller.URL, "https://")
	for name, insecure := range map[string]bool{"refused": true, "not reached": false} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			problem := configureProviderIn(tflogtest.RootLogger(t.Context(), &log), t, map[string]any{
				"api_url":  "https://url-user:url-secret@" + host + "/base?token=url-token",
				"username": "login-user", "password": "login-secret", "allow_insecure": insecure,
			})
			for where, text := range map[string]string{"log": log.String(), "error": problem} {
				if !strings.Contains(text, host+"/base") {
					t.Errorf("the %s does not name the controller: %s", where, text)
				}
				for _, private := range []string{"login-user", "login-secret", "url-user", "url-secret", "url-token"} {
					if strings.Contains(text, private) {
						t.Errorf("the %s holds %s: %s", where, private, text)
					}
				}
			}
		})
	}
}
