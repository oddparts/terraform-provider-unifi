package unifi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
)

// commandController records each device command and answers it with status and
// body.
func commandController(t *testing.T, status int, body string) (*Client, *[]string) {
	t.Helper()
	var commands []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.101"}}`))
			return
		}
		sent, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}
		commands = append(commands, req.Method+" "+req.URL.Path+" "+strings.TrimSpace(string(sent)))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	return &Client{ApiClient: api, Site: "default"}, &commands
}

func invokeAction(t *testing.T, a action.Action, client *Client, config map[string]any) string {
	t.Helper()
	ctx := context.Background()
	var configured action.ConfigureResponse
	checkedAs[action.ActionWithConfigure](t, a).Configure(ctx,
		action.ConfigureRequest{ProviderData: client}, &configured)
	var schema action.SchemaResponse
	a.Schema(ctx, action.SchemaRequest{}, &schema)
	typ, ok := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatal("the schema is not an object")
	}
	values := map[string]tftypes.Value{}
	for name, attributeType := range typ.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, config[name])
	}
	var response action.InvokeResponse
	a.Invoke(ctx, action.InvokeRequest{
		Config: tfsdk.Config{Schema: schema.Schema, Raw: tftypes.NewValue(typ, values)},
	}, &response)
	var messages []string
	for _, diagnostic := range response.Diagnostics {
		messages = append(messages, diagnostic.Summary()+": "+diagnostic.Detail())
	}
	return strings.Join(messages, "\n")
}

func TestDeviceActionsSendOneCommand(t *testing.T) {
	const (
		mac  = "00:11:22:33:44:55"
		post = "POST /proxy/network/api/s/default/cmd/devmgr "
	)
	for _, tc := range []struct {
		name   string
		action func() action.Action
		config map[string]any
		want   string
	}{
		{"restart", NewDeviceRestartAction, nil, `{"cmd":"restart","mac":"00:11:22:33:44:55"}`},
		{"locate", NewDeviceLocateAction, map[string]any{"enabled": true}, `{"cmd":"set-locate","mac":"00:11:22:33:44:55"}`},
		{"stop locating", NewDeviceLocateAction, map[string]any{"enabled": false}, `{"cmd":"unset-locate","mac":"00:11:22:33:44:55"}`},
		{"upgrade", NewDeviceUpgradeAction, nil, `{"cmd":"upgrade","mac":"00:11:22:33:44:55"}`},
		{
			"upgrade from url", NewDeviceUpgradeAction,
			map[string]any{"url": "https://example.com/fw.bin"},
			`{"cmd":"upgrade-external","mac":"00:11:22:33:44:55","url":"https://example.com/fw.bin"}`,
		},
		{
			"power cycle", NewPortPowerCycleAction,
			map[string]any{"port_number": 3},
			`{"cmd":"power-cycle","mac":"00:11:22:33:44:55","port_idx":3}`,
		},
	} {
		config := map[string]any{"device_mac": mac}
		for name, value := range tc.config {
			config[name] = value
		}
		// A refused or failed command must not be sent again.
		for _, answer := range []struct {
			status int
			body   string
			failed bool
		}{
			{http.StatusOK, `{"meta":{"rc":"ok"},"data":[]}`, false},
			{http.StatusOK, `{"meta":{"rc":"error","msg":"api.err.UnknownDevice"},"data":[]}`, true},
			{http.StatusInternalServerError, `{}`, true},
			{http.StatusBadGateway, `{}`, true},
		} {
			t.Run(fmt.Sprintf("%s/%d/failed=%t", tc.name, answer.status, answer.failed), func(t *testing.T) {
				client, commands := commandController(t, answer.status, answer.body)
				messages := invokeAction(t, tc.action(), client, config)
				if (messages != "") != answer.failed {
					t.Errorf("diagnostics = %q, want failed %t", messages, answer.failed)
				}
				if want := []string{post + tc.want}; !slices.Equal(*commands, want) {
					t.Errorf("sent %q, want %q", *commands, want)
				}
			})
		}
	}
}

func TestPortPowerCycleRefusesPortZero(t *testing.T) {
	client, commands := commandController(t, http.StatusOK, `{"meta":{"rc":"ok"}}`)
	messages := invokeAction(t, NewPortPowerCycleAction(), client,
		map[string]any{"device_mac": "00:11:22:33:44:55", "port_number": 0})
	if !strings.Contains(messages, "counts from 1") || len(*commands) != 0 {
		t.Errorf("diagnostics = %q, sent %q", messages, *commands)
	}
}

// testAccDeviceActionConfig adopts mac and runs actions, a list of action
// blocks by address, in order.
func testAccDeviceActionConfig(mac, actions, blocks string) string {
	return fmt.Sprintf(`
resource "unifi_device" "action_target" {
  mac               = %[1]q
  name              = "Device Action Target"
  allow_adoption    = true
  forget_on_destroy = false

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [%[2]s]
    }
  }
}
%[3]s
`, mac, actions, blocks)
}

func testAccDeviceActions(t *testing.T, step func(mac string) resource.TestStep) {
	t.Helper()
	mac := os.Getenv(acctestenv.EnvAccLiveSwitchMAC)
	if mac == "" {
		t.Skipf("%s not set; the lane has no device that answers commands", acctestenv.EnvAccLiveSwitchMAC)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{step(mac)},
	})
}

// testAccRawDevice is the controller's own document for mac, or nil.
func testAccRawDevice(t *testing.T, mac string) map[string]any {
	t.Helper()
	base, client := rawWireSession(t)
	devices, _ := rawDocuments(t, base, client, "/api/s/"+testAccDeviceSite()+"/stat/device")
	for _, device := range devices {
		if device["mac"] == mac {
			return device
		}
	}
	return nil
}

// testAccWaitRebooted waits until the device is connected again with less
// uptime than has passed since start, when it was already running.
func testAccWaitRebooted(t *testing.T, mac string, start time.Time) map[string]any {
	t.Helper()
	var seen map[string]any
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		seen = testAccRawDevice(t, mac)
		uptime, ok := seen["uptime"].(float64)
		if ok && uptime < time.Since(start).Seconds() && seen["state"] == float64(ui.DeviceStateConnected) {
			return seen
		}
	}
	t.Fatalf("%s never came back from a restart: state %v, uptime %v, version %v",
		mac, seen["state"], seen["uptime"], seen["version"])
	return nil
}

func TestAccDeviceActions_locateAndRestart(t *testing.T) {
	testAccDeviceActions(t, func(mac string) resource.TestStep {
		start := time.Now()
		return resource.TestStep{
			Config: testAccDeviceActionConfig(mac, `
        action.unifi_device_locate.start,
        action.unifi_device_locate.stop,
        action.unifi_device_restart.test,
      `, fmt.Sprintf(`
action "unifi_device_locate" "start" {
  config {
    device_mac = %[1]q
    enabled    = true
  }
}

action "unifi_device_locate" "stop" {
  config {
    device_mac = %[1]q
    enabled    = false
  }
}

action "unifi_device_restart" "test" {
  config {
    device_mac = %[1]q
  }
}
`, mac)),
			PostApplyFunc: func() { testAccWaitRebooted(t, mac, start) },
		}
	})
}

func TestAccDeviceActions_portPowerCycle(t *testing.T) {
	testAccDeviceActions(t, func(mac string) resource.TestStep {
		return resource.TestStep{
			Config: testAccDeviceActionConfig(mac, "action.unifi_port_power_cycle.test", fmt.Sprintf(`
action "unifi_port_power_cycle" "test" {
  config {
    device_mac  = %q
    port_number = 3
  }
}
`, mac)),
			// The controller has to know the ports: one without PoE is refused.
			PostApplyFunc: func() {
				client, err := testAccRawClient(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if err := client.PowerCyclePort(t.Context(), testAccDeviceSite(), mac, 9); err == nil {
					t.Error("the controller power-cycled port 9, an SFP port")
				}
			},
		}
	})
}

func TestAccDeviceActions_upgrade(t *testing.T) {
	testAccDeviceActions(t, func(mac string) resource.TestStep {
		start, before := time.Now(), testAccRawDevice(t, mac)["version"]
		return resource.TestStep{
			Config: testAccDeviceActionConfig(mac, "action.unifi_device_upgrade.test", fmt.Sprintf(`
action "unifi_device_upgrade" "test" {
  config {
    device_mac = %q
  }
}
`, mac)),
			PostApplyFunc: func() {
				if after := testAccWaitRebooted(t, mac, start)["version"]; after == before {
					t.Errorf("the device still runs %v", after)
				}
			},
		}
	})
}
