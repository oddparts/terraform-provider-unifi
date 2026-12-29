package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// rehomeServer answers stat/device/<mac> the way Network 11.0.104 did after
// an in-place upgrade: the known MAC comes back under its new UUID, and any
// other MAC is 400 api.err.UnknownDevice.
func rehomeServer(t *testing.T, mac, newID string, status int) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.0.104"}}`))
		case "/proxy/network/api/s/default/stat/device/" + mac:
			if status != http.StatusOK {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"meta":{"rc":"error","msg":"api.err.ServerBusy"},"data":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[{"_id":"` + newID + `","mac":"` + mac + `"}]}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"meta":{"rc":"error","msg":"api.err.UnknownDevice"},"data":[]}`))
		}
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api
}

func TestDeviceRehomeFindsTheDeviceByItsMAC(t *testing.T) {
	const mac, newID = "00:15:6d:00:00:03", "f00beb18-12fd-4881-86c2-3482f160fdee"
	rehome := deviceRehome(rehomeServer(t, mac, newID, http.StatusOK))
	device, err := rehome(context.Background(), "default",
		&deviceKitModel{MAC: hwtypes.NewMACAddressValue(mac)})
	if err != nil {
		t.Fatal(err)
	}
	if device == nil || device.ID != newID {
		t.Fatalf("device = %+v, want id %q", device, newID)
	}
}

func TestDeviceRehomeTreatsAnUnknownMACAsNoMatch(t *testing.T) {
	rehome := deviceRehome(rehomeServer(t, "00:15:6d:00:00:03", "x", http.StatusOK))
	for _, mac := range []string{"00:15:6d:00:00:04", ""} {
		device, err := rehome(context.Background(), "default",
			&deviceKitModel{MAC: hwtypes.NewMACAddressValue(mac)})
		if err != nil || device != nil {
			t.Errorf("mac %q: device = %+v, err = %v; want no match and no error", mac, device, err)
		}
	}
}

func TestDeviceRehomeReportsAControllerFailure(t *testing.T) {
	const mac = "00:15:6d:00:00:03"
	rehome := deviceRehome(rehomeServer(t, mac, "x", http.StatusBadRequest))
	if _, err := rehome(context.Background(), "default",
		&deviceKitModel{MAC: hwtypes.NewMACAddressValue(mac)}); err == nil {
		t.Fatal("a controller error was read as no match; the stale-id error would then send the practitioner to re-import a device that exists")
	}
}
