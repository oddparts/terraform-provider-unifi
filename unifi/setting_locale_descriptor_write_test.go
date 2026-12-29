package unifi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// A UniFi OS console's refusal of a locale write comes back saying where the
// locale is managed, with the controller's own code kept.
func TestLocaleWriteNoEditNamesTheConsole(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.109"}}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"meta":{"rc":"error","msg":"` + localeNoEdit + `"},"data":[]}`))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	got := settingWriteError(t, api, localeKitSection, func(m *settingResourceModel) {
		m.Locale = settingSectionObject(localeAttrTypes, "timezone", types.StringValue("America/New_York"))
	})
	for _, want := range []string{"this console manages locale; set it in UniFi OS settings", localeNoEdit} {
		if !strings.Contains(got, want) {
			t.Errorf("error %q does not mention %q", got, want)
		}
	}
	var apiErr *ui.APIError
	if !errors.As(localeWriteError(&ui.APIError{RC: localeNoEdit}), &apiErr) {
		t.Error("the controller's error is no longer reachable with errors.As")
	}
}

// settingWriteError writes one section against api and returns the refusal.
func settingWriteError(
	t *testing.T, api *ui.ApiClient,
	section func(*ui.ApiClient) resourcekit.Section[settingResourceModel],
	configure func(*settingResourceModel),
) string {
	t.Helper()
	var plan settingResourceModel
	configure(&plan)
	diags := section(api).Write(t.Context(), "default", &plan, nil, "Updating")
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %v, want one refusal", diags)
	}
	return diags[0].Detail()
}

// settingSectionObject is a section object configuring one member.
func settingSectionObject(attrTypes map[string]attr.Type, name string, value attr.Value) types.Object {
	members := map[string]attr.Value{}
	for member, typ := range attrTypes {
		null, err := typ.ValueFromTerraform(context.Background(), tftypes.NewValue(typ.TerraformType(context.Background()), nil))
		if err != nil {
			panic(err)
		}
		members[member] = null
	}
	members[name] = value
	return types.ObjectValueMust(attrTypes, members)
}

func TestLocaleWriteErrorLeavesOtherErrorsAlone(t *testing.T) {
	other := &ui.APIError{RC: "api.err.Invalid", Message: "api.err.Invalid"}
	if got := localeWriteError(other); got != error(other) {
		t.Fatalf("localeWriteError rewrote an unrelated error: %v", got)
	}
	if got := localeWriteError(nil); got != nil {
		t.Fatalf("localeWriteError(nil) = %v, want nil", got)
	}
}
