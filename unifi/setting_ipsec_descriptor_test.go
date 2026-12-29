package unifi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

func TestIpsecUsesTheV2Endpoint(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.109"}}`))
			return
		}
		body, _ := io.ReadAll(req.Body)
		requests = append(requests, req.Method+" "+req.URL.Path+" "+strings.TrimSpace(string(body)))
		_, _ = w.Write([]byte(`{"ikev2_reauthentication_method":"break-before-make"}`))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	backend := ipsecKitBackend(api)

	written, err := backend.UpdateFields(context.Background(), "default",
		&settings.Ipsec{Ikev2ReauthenticationMethod: new("break-before-make")}, "ikev2_reauthentication_method")
	if err != nil {
		t.Fatalf("UpdateFields: %v", err)
	}
	read, err := backend.Read(context.Background(), "default", "")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	for _, got := range []*settings.Ipsec{written, read} {
		if util.OrZero(got.Ikev2ReauthenticationMethod) != "break-before-make" {
			t.Errorf("method = %q, want the controller's answer", util.OrZero(got.Ikev2ReauthenticationMethod))
		}
	}
	const path = "/proxy/network/v2/api/site/default/settings/ipsec"
	want := []string{
		"POST " + path + ` {"ikev2_reauthentication_method":"break-before-make"}`,
		"GET " + path + " ",
	}
	if strings.Join(requests, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(requests, "\n"), strings.Join(want, "\n"))
	}
}

// TestIpsecNestedSchemaHasExactlyItsAttributes guards ipsecNestedSchema's
// type assertion against a generator regression: "ipsec" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestIpsecNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["ipsec"]; !ok {
		t.Fatal(`the generated setting schema has no "ipsec" attribute`)
	}
	nested := ipsecNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("ipsec has %d attribute(s), want 1; update ipsecKitSpec and this count together",
			len(nested.Attributes))
	}
}
