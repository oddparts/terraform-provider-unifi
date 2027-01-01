package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// deviceImportServer answers stat/device/<mac> for one device in one site and
// counts every device lookup, so a test can tell whether the import resolved
// a MAC, asked the wrong site, or never looked at all.
func deviceImportServer(t *testing.T, site, mac, id string) (*ui.ApiClient, *int) {
	t.Helper()
	lookups := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.109"}}`))
		case req.URL.Path == "/proxy/network/api/s/"+site+"/stat/device/"+mac:
			lookups++
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[{"_id":"` + id + `","mac":"` + mac + `"}]}`))
		case strings.Contains(req.URL.Path, "/stat/device/"):
			lookups++
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"meta":{"rc":"error","msg":"api.err.UnknownDevice"},"data":[]}`))
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api, &lookups
}

func importDevice(t *testing.T, api *ui.ApiClient, handle string) *fwresource.ImportStateResponse {
	t.Helper()
	ctx := context.Background()
	r := newDeviceKitResource()
	r.api = api
	r.DefaultSite = "default"
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
	var identityResp fwresource.IdentitySchemaResponse
	r.IdentitySchema(ctx, fwresource.IdentitySchemaRequest{}, &identityResp)
	resp := &fwresource.ImportStateResponse{
		State: tfsdk.State{
			Schema: schemaResp.Schema,
			Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		},
		Identity: &tfsdk.ResourceIdentity{
			Schema: identityResp.IdentitySchema,
			Raw:    tftypes.NewValue(identityResp.IdentitySchema.Type().TerraformType(ctx), nil),
		},
	}
	r.ImportState(ctx, fwresource.ImportStateRequest{ID: handle}, resp)
	return resp
}

func stateString(t *testing.T, resp *fwresource.ImportStateResponse, name string) string {
	t.Helper()
	var value types.String
	if diags := resp.State.GetAttribute(context.Background(), path.Root(name), &value); diags.HasError() {
		t.Fatalf("read %s: %v", name, diags)
	}
	return value.ValueString()
}

// 0.101.2 took a MAC; the kit's generic "site:id" split rejected one, because
// a MAC is full of colons.
func TestDeviceImportResolvesAMACHandle(t *testing.T) {
	const id = "6b088ab956be2b5725b73ba0"
	for _, testCase := range []struct{ handle, site string }{
		{"00:15:6d:00:00:03", "default"},
		{"00:15:6D:00:00:03", "default"},
		{"00-15-6d-00-00-03", "default"},
		{"00156d000003", "default"},
		{"other:00:15:6d:00:00:03", "other"},
	} {
		t.Run(testCase.handle, func(t *testing.T) {
			api, lookups := deviceImportServer(t, testCase.site, "00:15:6d:00:00:03", id)
			resp := importDevice(t, api, testCase.handle)
			if resp.Diagnostics.HasError() {
				t.Fatalf("import of %q: %v", testCase.handle, resp.Diagnostics)
			}
			if *lookups != 1 {
				t.Errorf("made %d device lookups, want 1", *lookups)
			}
			if got := stateString(t, resp, "id"); got != id {
				t.Errorf("id = %q, want %q", got, id)
			}
			if testCase.site != "default" {
				if got := stateString(t, resp, "site"); got != testCase.site {
					t.Errorf("site = %q, want %q", got, testCase.site)
				}
			}
		})
	}
}

func TestDeviceImportStillTakesAnID(t *testing.T) {
	api, lookups := deviceImportServer(t, "default", "00:15:6d:00:00:03", "unused")
	for _, handle := range []string{"6b088ab956be2b5725b73ba0", "other:6b088ab956be2b5725b73ba0"} {
		resp := importDevice(t, api, handle)
		if resp.Diagnostics.HasError() {
			t.Fatalf("import of %q: %v", handle, resp.Diagnostics)
		}
		if got := stateString(t, resp, "id"); got != "6b088ab956be2b5725b73ba0" {
			t.Errorf("%q: id = %q", handle, got)
		}
	}
	if *lookups != 0 {
		t.Errorf("an id handle made %d device lookups", *lookups)
	}
}

func TestDeviceImportNamesAnUnknownMAC(t *testing.T) {
	api, _ := deviceImportServer(t, "default", "00:15:6d:00:00:03", "x")
	resp := importDevice(t, api, "00:15:6d:00:00:04")
	if !resp.Diagnostics.HasError() {
		t.Fatal("an unknown MAC imported without error")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "00:15:6d:00:00:04") {
		t.Errorf("detail does not name the MAC: %s", detail)
	}
}

func TestDeviceImportByMACRequiresConfiguredClient(t *testing.T) {
	resp := importDevice(t, nil, "00:15:6d:00:00:03")
	if !resp.Diagnostics.HasError() {
		t.Fatal("MAC import with nil client succeeded without error")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "not configured") {
		t.Errorf("detail = %q, want unconfigured message", detail)
	}
}
