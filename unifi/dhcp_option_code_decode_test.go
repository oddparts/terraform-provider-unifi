package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// dhcpOptionController answers every dhcpoption create and read with one
// stored option whose code is spelled as code is.
func dhcpOptionController(t *testing.T, code string) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.0.104"}}`))
			return
		}
		if !strings.Contains(req.URL.Path, "/rest/dhcpoption") {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[{"_id":"opt-1","name":"tf-opt",` +
			`"type":"text","signed":false,"code":` + code + `}]}`))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api
}

// TestDHCPOptionBackendDecodesANumericCode covers the path
// TestAccDHCPOptionFramework_basic drives: a create and a read of an option
// with code "100". The controller may answer with the code as a JSON number,
// and both must still decode it.
func TestDHCPOptionBackendDecodesANumericCode(t *testing.T) {
	for name, code := range map[string]string{"number": `100`, "string": `"100"`} {
		t.Run(name, func(t *testing.T) {
			api := dhcpOptionController(t, code)
			backend := dhcpOptionKitBackend(api)
			create := resourcekit.CreateFrom[dhcpOptionKitModel, ui.DHCPOption, ui.DHCPOptionPatch](api.CreateDHCPOption)
			created, err := create(context.Background(), "default", resourcekit.Change[dhcpOptionKitModel]{},
				&ui.DHCPOptionPatch{Name: ui.Set("tf-opt"), Type: ui.Set("text"), Code: ui.Set("100")})
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if util.OrZero(created.Code) != "100" {
				t.Errorf("created code %q, want 100", util.OrZero(created.Code))
			}
			read, err := backend.Read(context.Background(), "default", "opt-1")
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			if util.OrZero(read.Code) != "100" {
				t.Errorf("read code %q, want 100", util.OrZero(read.Code))
			}
		})
	}
}
