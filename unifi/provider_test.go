package unifi

import (
	"context"
	"os"
	"runtime/debug"
	"testing"

	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"oddparts.dev/go-unifi/unifi"
)

var providerFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"unifi": providerserver.NewProtocol6WithError(New()),
}

var testAccProtoV6ProviderFactories = providerFactories

var _ *unifi.ApiClient

func TestMain(m *testing.M) {
	if os.Getenv("TF_ACC") == "" {
		// The plan and apply of a large schema is mostly garbage: collect it less often.
		debug.SetGCPercent(400)
		// short circuit non acceptance test runs
		os.Exit(m.Run())
	}

	// UNIFI_SKIP_CONTAINER skips booting a controller and uses pre-set UNIFI_* env vars.
	if os.Getenv("UNIFI_SKIP_CONTAINER") != "" {
		os.Exit(m.Run())
	}

	os.Exit(runAcceptanceTests(m))
}

func preCheck(t *testing.T) {
	variables := []string{
		"UNIFI_USERNAME",
		"UNIFI_PASSWORD",
		"UNIFI_API",
	}

	for _, variable := range variables {
		value := os.Getenv(variable)
		if value == "" {
			t.Fatalf("`%s` must be set for acceptance tests!", variable)
		}
	}
}

// testAccRawClient builds an API client from the same variables the provider
// reads, for checks Terraform state cannot make. The API key, which only the
// UniFi OS lane sets, spares the console a login per check: password logins
// there have outlasted a short check deadline late in a run.
func testAccRawClient(ctx context.Context) (*unifi.ApiClient, error) {
	return unifi.New(ctx, &unifi.Config{
		BaseURL:       os.Getenv("UNIFI_API"),
		Username:      os.Getenv("UNIFI_USERNAME"),
		Password:      os.Getenv("UNIFI_PASSWORD"),
		APIKey:        os.Getenv("UNIFI_API_KEY"),
		AllowInsecure: true,
	})
}

func TestClient_GetSiteName(t *testing.T) {
	tests := []struct {
		name string
		c    *Client
		want string
	}{
		{"default site", &Client{Site: "default"}, "default"},
		{"custom site", &Client{Site: "office"}, "office"},
		{"empty site", &Client{Site: ""}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.c.GetSiteName(); got != tt.want {
				t.Errorf("Client.GetSiteName() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNew(t *testing.T) {
	p := New()
	if p == nil {
		t.Fatal("New() returned nil")
	}
}

func Test_unifiProvider_Schema(t *testing.T) {
	p := &unifiProvider{}
	resp := &fwprovider.SchemaResponse{}
	p.Schema(context.Background(), fwprovider.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Errorf("Schema() produced errors: %v", resp.Diagnostics)
	}
	// TestProviderSchemaSnapshot walks resource, data source, action and
	// list-resource schemas but never the provider block itself, so this is
	// the only thing that checks these attributes exist. It doesn't give the
	// provider block the same protection every other surface has, though: an
	// attribute that appears here without also being named below wouldn't be
	// caught, the way the schema snapshot catches an unexpected attribute
	// elsewhere.
	for _, attr := range []string{
		"allow_insecure", "api_key", "api_url", "cloud_connector",
		"hardware_id", "password", "site", "username",
	} {
		if _, ok := resp.Schema.Attributes[attr]; !ok {
			t.Errorf("missing attribute %q", attr)
		}
	}
}

func Test_unifiProvider_Resources(t *testing.T) {
	p := &unifiProvider{}
	got := p.Resources(context.Background())
	if len(got) == 0 {
		t.Error("Resources() returned empty slice")
	}
	for i, factory := range got {
		if r := factory(); r == nil {
			t.Errorf("Resources()[%d]() returned nil", i)
		}
	}
}

func Test_unifiProvider_DataSources(t *testing.T) {
	p := &unifiProvider{}
	got := p.DataSources(context.Background())
	if len(got) == 0 {
		t.Error("DataSources() returned empty slice")
	}
	for i, factory := range got {
		if ds := factory(); ds == nil {
			t.Errorf("DataSources()[%d]() returned nil", i)
		}
	}
}

// Test_unifiProvider_EphemeralResources pins the current, deliberate state --
// no ephemeral resources are implemented yet -- so a future accidental
// deletion of a real entry, or an accidental nil return, is caught rather
// than silently passing.
func Test_unifiProvider_EphemeralResources(t *testing.T) {
	p := &unifiProvider{}
	got := p.EphemeralResources(context.Background())
	if got == nil {
		t.Error("EphemeralResources() returned nil, want a non-nil empty slice")
	}
	if len(got) != 0 {
		t.Errorf("EphemeralResources() = %d entries, want 0 (none implemented yet)", len(got))
	}
}

func Test_unifiProvider_Actions(t *testing.T) {
	p := &unifiProvider{}
	got := p.Actions(context.Background())
	if len(got) == 0 {
		t.Error("Actions() returned empty slice")
	}
	for i, factory := range got {
		if a := factory(); a == nil {
			t.Errorf("Actions()[%d]() returned nil", i)
		}
	}
}

func Test_unifiProvider_ListResources(t *testing.T) {
	p := &unifiProvider{}
	got := p.ListResources(context.Background())
	if len(got) == 0 {
		t.Error("ListResources() returned empty slice")
	}
	for i, factory := range got {
		if lr := factory(); lr == nil {
			t.Errorf("ListResources()[%d]() returned nil", i)
		}
	}
}
