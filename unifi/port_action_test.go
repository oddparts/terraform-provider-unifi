package unifi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	fwaction "github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// TestAccPortAction_persistsPoeOverride exercises the action through Terraform,
// then reads the controller rather than relying on action state (actions do not
// have any). The switch starts pending, so the managed device adopts it before
// the after-create trigger invokes the action.
func TestAccPortAction_persistsPoeOverride(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping port action acceptance test", acctestenv.EnvAccDeviceMAC)
	}

	client := testAccRawDeviceClient(t)
	device, err := client.GetDeviceByMAC(t.Context(), "default", mac)
	if err != nil {
		t.Fatal(err)
	}
	if util.OrZero(device.Adopted) { // one still pending has no settings to restore
		testAccRestoreDevice(t, client, "default", mac, "port_overrides")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{{
			Config: testAccPortActionConfig(mac, 1, "off"),
			PostApplyFunc: func() {
				assertPortPoeMode(t, mac, 1, "off")
			},
		}},
	})
}

// Two writes that both read the overrides before either stores them would keep
// only one change.
func TestPortWritesToOneDeviceTakeTurns(t *testing.T) {
	col := storedSwitch(port(1, "uplink"), port(2, "printer"))
	c := newWireController(t, col)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPut {
			time.Sleep(200 * time.Millisecond)
		}
		c.handle(t, w, req)
	}))
	defer slow.Close()
	r := newWireResource(t, slow.URL, "unifi_device")
	r.importID(t, deviceID)

	schemas, err := servedSchemas()
	if err != nil {
		t.Fatal(err)
	}
	typ, ok := schemas.ActionSchemas["unifi_port"].Schema.ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the unifi_port schema is not an object")
	}
	config := dynamicValue(t, typ, tfValue(t, typ, map[string]any{"device_mac": deviceMAC, "port_number": 2, "poe_mode": "off"}))
	server := checkedAs[tfprotov6.ActionServer](t, r.server)
	done := make(chan error, 1)
	go func() {
		stream, err := server.InvokeAction(context.Background(), &tfprotov6.InvokeActionRequest{ActionType: "unifi_port", Config: config})
		if err == nil {
			for event := range stream.Events {
				if end, ok := event.Type.(tfprotov6.CompletedInvokeActionEventType); ok && len(end.Diagnostics) > 0 {
					err = errors.New(protoErrorText(end.Diagnostics))
				}
			}
		}
		done <- err
	}()
	r.apply(t, withPorts(portBlock(1, "trunk")))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	stored, _ := col.docs[0]["port_overrides"].([]any)
	if got := fmt.Sprint(stored); !strings.Contains(got, "name:trunk") || !strings.Contains(got, "poe_mode:off") {
		t.Errorf("the switch holds %v, want port 1 renamed and port 2 without PoE", got)
	}
}

func testAccPortActionConfig(mac string, port int64, poeMode string) string {
	return fmt.Sprintf(`
resource "unifi_device" "port_action_target" {
  mac               = %q
  name              = "Port Action Target"
  allow_adoption    = true
  forget_on_destroy = false

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.unifi_port.test]
    }
  }
}

action "unifi_port" "test" {
  config {
    device_mac  = %q
    port_number = %d
    poe_mode    = %q
  }
}
`, mac, mac, port, poeMode)
}

func assertPortPoeMode(t *testing.T, mac string, port int64, wantMode string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client, err := testAccRawClient(ctx)
	if err != nil {
		t.Fatalf("connect to controller after action: %v", err)
	}

	for {
		device, getErr := client.GetDeviceByMAC(ctx, "default", mac)
		if getErr == nil {
			for _, override := range device.PortOverrides {
				if override.PortIDX != nil && *override.PortIDX == port && util.OrZero(override.PoeMode) == wantMode {
					return
				}
			}
			err = fmt.Errorf("port %d has no persisted poe_mode %q override", port, wantMode)
		} else {
			err = getErr
		}
		if ctx.Err() != nil {
			t.Fatalf("read port override after action: %v", err)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func TestNewPortAction(t *testing.T) {
	got := NewPortAction()
	if got == nil {
		t.Fatal("NewPortAction() returned nil")
	}
}

func Test_portAction_Schema(t *testing.T) {
	tests := []struct {
		name      string
		wantAttrs []string
	}{
		{
			name:      "has_required_attributes",
			wantAttrs: []string{"device_mac", "port_number", "poe_mode", "timeouts"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &portAction{}
			resp := &fwaction.SchemaResponse{}
			a.Schema(context.Background(), fwaction.SchemaRequest{}, resp)
			for _, attr := range tt.wantAttrs {
				if _, ok := resp.Schema.Attributes[attr]; !ok {
					t.Errorf("expected attribute %q in schema", attr)
				}
			}
		})
	}
}
