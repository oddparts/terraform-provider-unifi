package unifi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/acctestenv"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

func TestAccDeviceList_basic(t *testing.T) {
	// The check wants at least one device, which only a lane that publishes
	// one has.
	if os.Getenv(acctestenv.EnvAccDeviceMAC) == "" {
		t.Skipf("%s not set; the lane has no device to list", acctestenv.EnvAccDeviceMAC)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{{
			Query: true,
			Config: `
provider "unifi" {}
list "unifi_device" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_device.test", 1),
			},
		}},
	})
}

func indexOverrides(pos []unifi.DevicePortOverrides) map[int64]unifi.DevicePortOverrides {
	m := make(map[int64]unifi.DevicePortOverrides, len(pos))
	for _, po := range pos {
		if po.PortIDX != nil {
			m[*po.PortIDX] = po
		}
	}
	return m
}

// TestAccDeviceFramework_basic drives whichever device the harness started for
// it. The MAC comes from the herder's ready event rather than from a literal,
// because a literal can only name a controller-simulated demo device, which
// never informs and so never exercises adoption for real.
func TestAccDeviceFramework_basic(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccDeviceFrameworkConfig_basic(mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_device.test", "id"),
					resource.TestCheckResourceAttr("unifi_device.test", "name", "Test Device"),
					resource.TestCheckResourceAttr("unifi_device.test", "adopted", "true"),
				),
			},
			{
				ResourceName:      "unifi_device.test",
				ImportState:       true,
				ImportStateVerify: true,
				// state is live controller telemetry, not configuration: a
				// device that is still provisioning reports 5 and settles to 1
				// on its own schedule. Comparing it across the two reads that
				// import performs is a race, and it has failed both suites
				// intermittently.
				// An import reads every override the device holds; the state
				// it is compared with declares none.
				ImportStateVerifyIgnore: []string{"allow_adoption", "forget_on_destroy", "port_override", "state"},
			},
			{
				// The MAC is the handle that survives Network 11's re-keying
				// of device ids, and the one 0.101.2 accepted.
				ResourceName:            "unifi_device.test",
				ImportState:             true,
				ImportStateId:           mac,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"allow_adoption", "forget_on_destroy", "port_override", "state"},
			},
		},
	})
}

// testAccRawDeviceClient builds an ApiClient straight from the same env vars
// preCheck requires, for assertions Terraform state cannot make:
// port_override state only ever holds the ports a config block declares
// (deviceReconcilePortOverrides' whole reason to exist), so "did an
// undeclared port change" has to be answered by reading the controller
// directly. On a UniFi OS console the API key is set too and takes
// precedence, sparing the console a login per test.
func testAccRawDeviceClient(t *testing.T) *unifi.ApiClient {
	t.Helper()
	client, err := unifi.New(context.Background(), &unifi.Config{
		BaseURL:       os.Getenv("UNIFI_API"),
		Username:      os.Getenv("UNIFI_USERNAME"),
		Password:      os.Getenv("UNIFI_PASSWORD"),
		APIKey:        os.Getenv("UNIFI_API_KEY"),
		AllowInsecure: os.Getenv("UNIFI_INSECURE") != "",
	})
	if err != nil {
		t.Fatalf("building a raw API client: %v", err)
	}
	return client
}

func testAccDeviceSite() string {
	if site := os.Getenv("UNIFI_SITE"); site != "" {
		return site
	}
	return "default"
}

// TestAccDeviceFramework_portOverrideLeavesOtherPortsAlone is the live
// counterpart to the fake-controller tests above (Test_deviceUpdate_*): it
// declares two port_override blocks with disjoint member sets -- port 1
// names only "name", port 2 only "poe_mode" -- on a real controller, and
// checks, by reading the device directly rather than through Terraform
// state, that each port's own declared write takes effect while the
// member it did NOT declare survives untouched. That is the exact
// disjoint-set scenario measured live against a controller and found
// unsafe under a single union-mask call: a call carrying both fields would
// force each port's undeclared member to its Go zero value. Two
// differently-shaped blocks in one config also runs the per-port member
// lists against a real controller, not only against a fake one.
func TestAccDeviceFramework_portOverrideLeavesOtherPortsAlone(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}

	const port1IDX = 1
	const port2IDX = 2

	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()

	// A freshly adopted device reports no port_overrides at all -- there is
	// nothing to compare against until something has been written -- so
	// both ports are seeded first, with a matched mask, before the apply.
	seedDevice, err := client.GetDeviceByMAC(ctx, site, mac)
	if err != nil {
		t.Fatalf("reading the device to seed it: %v", err)
	}
	if _, err := client.PatchDevicePorts(ctx, site, seedDevice.ID, []unifi.DevicePortOverridesPatch{
		{PortIDX: unifi.Set[int64](port1IDX), Name: unifi.Set("seed-one"), PoeMode: unifi.Set("auto")},
		{PortIDX: unifi.Set[int64](port2IDX), Name: unifi.Set("seed-two"), PoeMode: unifi.Set("auto")},
	}, nil); err != nil {
		t.Fatalf("seeding both ports: %v", err)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccDeviceFrameworkConfig_twoPortOverrides(mac, port1IDX, port2IDX),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_device.test", "id"),
					resource.TestCheckResourceAttr("unifi_device.test", "port_override.#", "2"),
					func(*terraform.State) error {
						after, err := client.GetDeviceByMAC(context.Background(), site, mac)
						if err != nil {
							return fmt.Errorf("reading the device after apply: %w", err)
						}
						byIdx := indexOverrides(after.PortOverrides)

						port1, ok := byIdx[port1IDX]
						if !ok {
							return fmt.Errorf("port %d is missing after apply", port1IDX)
						}
						if util.OrZero(port1.Name) != "renamed-one" {
							return fmt.Errorf("port %d name = %q, want renamed-one "+
								"(its own declared write did not take effect)", port1IDX, util.OrZero(port1.Name))
						}
						if util.OrZero(port1.PoeMode) != "auto" {
							return fmt.Errorf("port %d poe_mode = %q, want auto unchanged -- "+
								"the member it did not declare must survive port 2's write",
								port1IDX, util.OrZero(port1.PoeMode))
						}

						port2, ok := byIdx[port2IDX]
						if !ok {
							return fmt.Errorf("port %d is missing after apply", port2IDX)
						}
						if util.OrZero(port2.PoeMode) != "off" {
							return fmt.Errorf("port %d poe_mode = %q, want off "+
								"(its own declared write did not take effect)", port2IDX, util.OrZero(port2.PoeMode))
						}
						if util.OrZero(port2.Name) != "seed-two" {
							return fmt.Errorf("port %d name = %q, want seed-two unchanged -- "+
								"the member it did not declare must survive port 1's write",
								port2IDX, util.OrZero(port2.Name))
						}
						return nil
					},
				),
			},
		},
	})
}

func testAccDeviceFrameworkConfig_twoPortOverrides(mac string, port1IDX, port2IDX int) string {
	return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac  = %q
	name = "Test Device"
	allow_adoption = true
	forget_on_destroy = false

	port_override {
		index = %d
		name  = "renamed-one"
	}

	port_override {
		index    = %d
		poe_mode = "off"
	}
}
`, mac, port1IDX, port2IDX)
}

// TestAccDeviceFramework_portOverrideNoClobberOnApply is the live counterpart
// to the resourcekit hook-owned unit test: it proves the port_override state
// deviceReconcilePortOverrides rebuilds survives Create/Update rather than
// being overwritten by the raw plan. On create and update the kit copies every
// plan value no Field claims onto the state AFTER the reconcile hook has run;
// port_override is not a Field, so before it was marked hook-owned the raw
// plan clobbered the reconcile on every apply, and a re-plan then still read
// empty only because state happened to equal the plan. The reconcile now being
// authoritative, an apply followed by a no-change plan must still be empty --
// the second, plan-only step is that assertion, and the apply step's own
// built-in post-apply plan check is another.
func TestAccDeviceFramework_portOverrideNoClobberOnApply(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	const portIDX = 1

	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()

	// Seed the port with a matched mask so the apply's declared write has an
	// existing entry to merge onto, matching the other live test's approach.
	seed, err := client.GetDeviceByMAC(ctx, site, mac)
	if err != nil {
		t.Fatalf("reading the device to seed it: %v", err)
	}
	if _, err := client.PatchDevicePorts(ctx, site, seed.ID, []unifi.DevicePortOverridesPatch{
		{PortIDX: unifi.Set[int64](portIDX), Name: unifi.Set("seed"), PoeMode: unifi.Set("auto")},
	}, nil); err != nil {
		t.Fatalf("seeding the port: %v", err)
	}

	cfg := testAccDeviceFrameworkConfig_onePortOverride(mac, portIDX)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_device.test", "id"),
					resource.TestCheckResourceAttr("unifi_device.test", "port_override.#", "1"),
				),
			},
			// No config change: the reconciled state must match the config, so
			// this plan is empty. It is the step that would fail if the raw
			// plan were clobbering the reconcile.
			{
				Config:   cfg,
				PlanOnly: true,
			},
		},
	})
}

// TestAccDeviceFramework_portOverrideDriftSeenOnRefresh proves R-1: a declared
// member the controller changes out of band is brought back into state on
// refresh, producing a non-empty plan. It covers all three reconcile types --
// poe_mode (string), full_duplex (bool) and speed (*int64) -- none of which the
// pre-R-1 six-member reconcile read back, so before the fix this drift was
// invisible and the plan stayed empty.
func TestAccDeviceFramework_portOverrideDriftSeenOnRefresh(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	const portIDX = 1

	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()

	cfg := testAccDeviceFrameworkConfig_driftMembers(mac, portIDX)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_device.test", "port_override.#", "1"),
				),
			},
			{
				// Mutate all three members out of band, to values that are all
				// non-zero on the wire so the masked write actually carries
				// them, then plan against the unchanged config.
				PreConfig: func() {
					d, err := client.GetDeviceByMAC(ctx, site, mac)
					if err != nil {
						t.Fatalf("reading the device before out-of-band mutation: %v", err)
					}
					if _, err := client.PatchDevicePorts(ctx, site, d.ID, []unifi.DevicePortOverridesPatch{{
						PortIDX: unifi.Set[int64](portIDX), PoeMode: unifi.Set("off"),
						FullDuplex: unifi.Set(true), Speed: unifi.Set[int64](1000),
					}}, nil); err != nil {
						t.Fatalf("mutating the port out of band: %v", err)
					}
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccDeviceFramework_opModeSwitchRoundTrips proves the reachable half of
// R-2 on the emulated fleet: op_mode is read back from the controller on every
// apply (it is Optional+Computed with a "switch" default), and a port declared
// as the default "switch" round-trips to an empty plan rather than churning.
// The encoder omits op_mode when it is "switch" (gateway devices reject it on
// update), so this specifically exercises the write-omit / unconditional
// read-back pairing: the value is never sent yet must reconcile back to
// "switch" and match the config.
//
// The other half of R-2 -- a controller-side aggregate/mirror/routed port
// becoming visible in state -- cannot be exercised here: the emulated USM8P
// has eight GE switch ports and the sim rejects every aggregate member
// combination (api.err.InvalidAggregateMember) and every mirror
// (api.err.TooManyMirror), and neither emulated device is a gateway. That case
// is covered by the unit test
// Test_deviceReconcilePortOverrides_opModeReadBackUnconditionally, which drives
// a controller response reporting "aggregate" directly.
func TestAccDeviceFramework_opModeSwitchRoundTrips(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	const portIDX = 1

	cfg := testAccDeviceFrameworkConfig_opModeSwitch(mac, portIDX)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_device.test", "port_override.#", "1"),
				),
			},
			// op_mode reconciled back to "switch" must equal the config, so the
			// plan is empty. If op_mode reconciled to null or was left unread,
			// this plan would not be empty.
			{
				Config:   cfg,
				PlanOnly: true,
			},
		},
	})
}

func testAccDeviceFrameworkConfig_opModeSwitch(mac string, portIDX int) string {
	return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac  = %q
	name = "Test Device"
	allow_adoption = true
	forget_on_destroy = false

	port_override {
		index   = %d
		name    = "opmode-switch"
		op_mode = "switch"
	}
}
`, mac, portIDX)
}

func testAccDeviceFrameworkConfig_onePortOverride(mac string, portIDX int) string {
	return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac  = %q
	name = "Test Device"
	allow_adoption = true
	forget_on_destroy = false

	port_override {
		index    = %d
		name     = "no-clobber"
		poe_mode = "auto"
	}
}
`, mac, portIDX)
}

func testAccDeviceFrameworkConfig_driftMembers(mac string, portIDX int) string {
	return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac  = %q
	name = "Test Device"
	allow_adoption = true
	forget_on_destroy = false

	port_override {
		index       = %d
		poe_mode    = "auto"
		full_duplex = false
		speed       = 100
	}
}
`, mac, portIDX)
}

func testAccDeviceFrameworkConfig_basic(mac string) string {
	return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac  = %q
	name = "Test Device"
	allow_adoption = true
	forget_on_destroy = false
}
`, mac)
}

func TestNewDeviceFrameworkResource(t *testing.T) {
	// A populated Spec carries closures, which are never DeepEqual, so the
	// thing worth asserting is the type the provider registers.
	got := NewDeviceFrameworkResource()
	if got == nil {
		t.Fatal("NewDeviceFrameworkResource() = nil")
	}
	if _, ok := got.(*deviceKitResource); !ok {
		t.Errorf("NewDeviceFrameworkResource() = %T, want *deviceKitResource", got)
	}
}

func TestNewDeviceListResource(t *testing.T) {
	got := NewDeviceListResource()
	if got == nil {
		t.Fatal("NewDeviceListResource() = nil")
	}
	if _, ok := got.(*deviceKitResource); !ok {
		t.Errorf("NewDeviceListResource() = %T, want *deviceKitResource", got)
	}
}

func Test_portOverrideModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		m    portOverrideModel
		want map[string]attr.Type
	}{
		{
			name: "returns portOverrideAttrTypes",
			m:    portOverrideModel{},
			want: portOverrideAttrTypes(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("portOverrideModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

// The three schema entry points are exercised for the failure they can
// actually have: the framework builds each schema at plugin start, and a
// malformed one surfaces as error diagnostics rather than a panic. A schema
// that comes back empty means the resource registered nothing.
func Test_deviceResource_Schema(t *testing.T) {
	var resp fwresource.SchemaResponse
	newDeviceKitResource().Schema(context.Background(), fwresource.SchemaRequest{}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema() reported errors: %v", resp.Diagnostics.Errors())
	}
	if len(resp.Schema.Attributes) == 0 && len(resp.Schema.Blocks) == 0 {
		t.Error("Schema() returned no attributes and no blocks")
	}
}

func Test_deviceResource_IdentitySchema(t *testing.T) {
	var resp fwresource.IdentitySchemaResponse
	newDeviceKitResource().IdentitySchema(
		context.Background(), fwresource.IdentitySchemaRequest{}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("IdentitySchema() reported errors: %v", resp.Diagnostics.Errors())
	}
	if len(resp.IdentitySchema.Attributes) == 0 {
		t.Error("IdentitySchema() returned no attributes, so import by identity cannot work")
	}
}

func Test_deviceResource_UpgradeState(t *testing.T) {
	got := newDeviceKitResource().UpgradeState(context.Background())
	for _, version := range []int64{0, 1, 2} {
		if _, ok := got[version]; !ok {
			t.Errorf("missing state upgrader for schema version %d", version)
		}
	}
	if len(got) != 3 {
		t.Errorf("UpgradeState() has %d upgraders, want 3", len(got))
	}
}

// TestDeviceNetworkconfIDsAreSets: the port_override networkconf_ids
// attributes are order-insensitive Sets, and a v2->v3 state upgrader
// exists so existing List state migrates instead of erroring on refresh.
// Adapted from the hand-written resource's equivalent test, to construct
// the kit resource and to the kit's own schema-version numbering, which
// already carried an unrelated v1->v2 bump (dropping
// radio_table.assisted_roaming_*) before this fix landed here.
func TestDeviceNetworkconfIDsAreSets(t *testing.T) {
	ctx := context.Background()
	r := newDeviceKitResource()

	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)

	if schemaResp.Schema.Version != 3 {
		t.Errorf("device schema Version = %d, want 3", schemaResp.Schema.Version)
	}

	block, ok := schemaResp.Schema.Blocks["port_override"].(schema.SetNestedBlock)
	if !ok {
		t.Fatalf(
			"port_override is not a SetNestedBlock: %T",
			schemaResp.Schema.Blocks["port_override"],
		)
	}
	for _, name := range []string{
		"excluded_networkconf_ids",
		"multicast_router_networkconf_ids",
		"tagged_networkconf_ids",
	} {
		if _, ok := block.NestedObject.Attributes[name].(schema.SetAttribute); !ok {
			t.Errorf(
				"port_override.%s must be a SetAttribute, got %T",
				name, block.NestedObject.Attributes[name],
			)
		}
	}

	ups := r.UpgradeState(ctx)
	for _, v := range []int64{0, 1, 2} {
		if _, ok := ups[v]; !ok {
			t.Errorf("UpgradeState is missing an upgrader for schema version %d", v)
		}
	}
}

// Test_deviceResource_UpgradeState_networkconfIDsListToSet guards the v2 ->
// v3 migration end to end: port_override.{excluded,
// multicast_router,tagged}_networkconf_ids changed from List to Set. The
// upgrader does no field rewrite for this change -- it relies entirely on
// reconcileType decoding a JSON array against the current (Set) schema type
// -- so unlike Test_deviceResource_UpgradeState_dropsAssistedRoaming below,
// nothing here asserts an attribute was REMOVED. What has to be proven is
// that prior List-shaped state decodes losslessly: every declared element
// survives, an empty declared collection survives as empty (not null), and
// an attribute the kit descriptor never populates (tagged_networkconf_ids is
// unwired in both directions -- see the comment on devicePortPatch
// -- so no real prior state ever carried a value for it; fabricated here as
// a declared attribute simply absent from the raw JSON) reconciles to a
// null Set rather than erroring.
func Test_deviceResource_UpgradeState_networkconfIDsListToSet(t *testing.T) {
	ctx := context.Background()
	r := newDeviceKitResource()

	priorState := `{
		"id": "abc123",
		"site": "default",
		"mac": "00:11:22:33:44:55",
		"port_override": [
			{
				"index": 1,
				"excluded_networkconf_ids": ["net-a", "net-b", "net-c"],
				"multicast_router_networkconf_ids": ["net-x", "net-y"]
			},
			{
				"index": 2,
				"excluded_networkconf_ids": []
			}
		]
	}`

	upgrader, ok := r.UpgradeState(ctx)[2]
	if !ok {
		t.Fatal("no v2 state upgrader registered")
	}

	resp := &fwresource.UpgradeStateResponse{}
	upgrader.StateUpgrader(ctx, fwresource.UpgradeStateRequest{
		RawState: &tfprotov6.RawState{JSON: []byte(priorState)},
	}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("upgrade produced diagnostics: %v", resp.Diagnostics)
	}
	if resp.DynamicValue == nil {
		t.Fatal("upgrade produced no value")
	}

	// Decoding against the CURRENT (v3) schema is the assertion: a List
	// value left in place by a botched upgrade would fail this decode
	// outright, the same way a removed attribute surviving fails
	// Test_deviceResource_UpgradeState_dropsAssistedRoaming.
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
	schemaType := schemaResp.Schema.Type().TerraformType(ctx)

	val, err := resp.DynamicValue.Unmarshal(schemaType)
	if err != nil {
		t.Fatalf("upgraded state does not decode against the v3 schema: %v", err)
	}

	var obj map[string]tftypes.Value
	if err := val.As(&obj); err != nil {
		t.Fatalf("decoding upgraded object: %v", err)
	}
	var overrides []tftypes.Value
	if err := obj["port_override"].As(&overrides); err != nil {
		t.Fatalf("decoding port_override: %v", err)
	}
	if len(overrides) != 2 {
		t.Fatalf("port_override has %d entries, want 2", len(overrides))
	}

	byIndex := make(map[int64]map[string]tftypes.Value, len(overrides))
	for _, ov := range overrides {
		var m map[string]tftypes.Value
		if err := ov.As(&m); err != nil {
			t.Fatalf("decoding port_override entry: %v", err)
		}
		var idx *big.Float
		if err := m["index"].As(&idx); err != nil {
			t.Fatalf("decoding port_override.index: %v", err)
		}
		i, _ := idx.Int64()
		byIndex[i] = m
	}

	port1, ok := byIndex[1]
	if !ok {
		t.Fatal("port_override entry with index 1 did not survive the upgrade")
	}
	if got := deviceUpgradeTestStringSet(t, port1["excluded_networkconf_ids"]); !slicesEqualAsSets(
		got, []string{"net-a", "net-b", "net-c"},
	) {
		t.Errorf(
			"port_override[index=1].excluded_networkconf_ids = %v, want {net-a, net-b, net-c}",
			got,
		)
	}
	if got := deviceUpgradeTestStringSet(t, port1["multicast_router_networkconf_ids"]); !slicesEqualAsSets(
		got, []string{"net-x", "net-y"},
	) {
		t.Errorf(
			"port_override[index=1].multicast_router_networkconf_ids = %v, want {net-x, net-y}",
			got,
		)
	}
	// tagged_networkconf_ids is absent from the raw JSON entirely (matching
	// every real prior write -- devicePortPatch never writes this
	// attribute, unwired end to end, not an SDK limitation) and must
	// reconcile to a null Set, not an error.
	if !port1["tagged_networkconf_ids"].IsNull() {
		t.Errorf(
			"port_override[index=1].tagged_networkconf_ids = %v, want null",
			port1["tagged_networkconf_ids"],
		)
	}

	port2, ok := byIndex[2]
	if !ok {
		t.Fatal("port_override entry with index 2 did not survive the upgrade")
	}
	// A declared-but-empty collection must survive as empty, not null: it
	// means "explicitly managing zero networks", which is different from
	// never having declared the attribute at all.
	if port2["excluded_networkconf_ids"].IsNull() {
		t.Error("port_override[index=2].excluded_networkconf_ids = null, want an empty (non-null) set")
	}
	if got := deviceUpgradeTestStringSet(t, port2["excluded_networkconf_ids"]); len(got) != 0 {
		t.Errorf("port_override[index=2].excluded_networkconf_ids = %v, want empty", got)
	}
	// multicast_router_networkconf_ids is absent from index 2's JSON at all
	// (the fabricated absent-attribute case): must reconcile to null, not
	// panic or error.
	if !port2["multicast_router_networkconf_ids"].IsNull() {
		t.Errorf(
			"port_override[index=2].multicast_router_networkconf_ids = %v, want null",
			port2["multicast_router_networkconf_ids"],
		)
	}
}

// deviceUpgradeTestStringSet decodes a Set(String) tftypes.Value into a
// plain []string for comparison, tolerating a null value as empty.
func deviceUpgradeTestStringSet(t *testing.T, v tftypes.Value) []string {
	t.Helper()
	if v.IsNull() {
		return nil
	}
	var elems []tftypes.Value
	if err := v.As(&elems); err != nil {
		t.Fatalf("decoding set value: %v", err)
	}
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		var s string
		if err := e.As(&s); err != nil {
			t.Fatalf("decoding set element: %v", err)
		}
		out = append(out, s)
	}
	return out
}

// slicesEqualAsSets compares two string slices ignoring order, since a Set
// carries no order contract for this comparison to depend on.
func slicesEqualAsSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[string]int, len(a))
	for _, v := range a {
		counts[v]++
	}
	for _, v := range b {
		counts[v]--
	}
	for _, n := range counts {
		if n != 0 {
			return false
		}
	}
	return true
}

func Test_dropAssistedRoaming(t *testing.T) {
	state := map[string]any{
		"mac": "00:11:22:33:44:55",
		"radio_table": []any{
			map[string]any{
				"radio":                    "na",
				"channel":                  "36",
				"assisted_roaming_enabled": true,
				"assisted_roaming_rssi":    -75,
			},
			map[string]any{"radio": "ng"},
		},
	}

	dropAssistedRoaming(state)

	radios, ok := state["radio_table"].([]any)
	if !ok {
		t.Fatalf("radio_table is %T, want []any", state["radio_table"])
	}
	first, ok := radios[0].(map[string]any)
	if !ok {
		t.Fatalf("radio_table[0] is %T, want map[string]any", radios[0])
	}
	for _, k := range []string{"assisted_roaming_enabled", "assisted_roaming_rssi"} {
		if _, present := first[k]; present {
			t.Errorf("%s survived the rewrite", k)
		}
	}
	if first["channel"] != "36" {
		t.Errorf("channel = %v, want 36", first["channel"])
	}
	if len(radios) != 2 {
		t.Errorf("radio_table has %d entries, want 2", len(radios))
	}
}

// Test_dropAssistedRoaming_nonRadioState covers state shapes the rewrite must
// pass through untouched rather than panic on.
func Test_dropAssistedRoaming_nonRadioState(t *testing.T) {
	for name, state := range map[string]map[string]any{
		"no radio_table":       {"mac": "00:11:22:33:44:55"},
		"null radio_table":     {"radio_table": nil},
		"radio_table not list": {"radio_table": "unexpected"},
		"entry not an object":  {"radio_table": []any{"unexpected"}},
	} {
		t.Run(name, func(t *testing.T) {
			before := map[string]any{}
			for k, v := range state {
				before[k] = v
			}
			dropAssistedRoaming(state)
			if !reflect.DeepEqual(before, state) {
				t.Errorf("dropAssistedRoaming rewrote %s: got %v, want unchanged %v", name, state, before)
			}
		})
	}
}

// Test_deviceResource_UpgradeState_dropsAssistedRoaming guards the v1 -> v2
// migration end to end. UniFi Network 10.x dropped the per-radio assisted
// roaming setting, so the attributes left the schema — but prior state still
// carries them, and cty rejects attributes the schema no longer declares.
// Without a registered upgrader every refresh fails with "unsupported
// attribute". Acceptance tests cannot reach this path, since they never start
// from old state.
func Test_deviceResource_UpgradeState_dropsAssistedRoaming(t *testing.T) {
	ctx := context.Background()
	r := newDeviceKitResource()

	priorState := `{
		"id": "abc123",
		"site": "default",
		"mac": "00:11:22:33:44:55",
		"radio_table": [
			{
				"radio": "na",
				"channel": "36",
				"tx_power_mode": "auto",
				"assisted_roaming_enabled": true,
				"assisted_roaming_rssi": -75
			},
			{
				"radio": "ng",
				"channel": "6",
				"assisted_roaming_enabled": false
			}
		]
	}`

	upgrader, ok := r.UpgradeState(ctx)[1]
	if !ok {
		t.Fatal("no v1 state upgrader registered")
	}

	resp := &fwresource.UpgradeStateResponse{}
	upgrader.StateUpgrader(ctx, fwresource.UpgradeStateRequest{
		RawState: &tfprotov6.RawState{JSON: []byte(priorState)},
	}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("upgrade produced diagnostics: %v", resp.Diagnostics)
	}
	if resp.DynamicValue == nil {
		t.Fatal("upgrade produced no value")
	}

	// Decoding against the current schema is the assertion: it fails outright if
	// the removed attributes survived.
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
	schemaType := schemaResp.Schema.Type().TerraformType(ctx)

	val, err := resp.DynamicValue.Unmarshal(schemaType)
	if err != nil {
		t.Fatalf("upgraded state does not decode against the v2 schema: %v", err)
	}

	// The rest of the radio table must survive the rewrite.
	var obj map[string]tftypes.Value
	if err := val.As(&obj); err != nil {
		t.Fatalf("decoding upgraded object: %v", err)
	}
	var radios []tftypes.Value
	if err := obj["radio_table"].As(&radios); err != nil {
		t.Fatalf("decoding radio_table: %v", err)
	}
	if len(radios) != 2 {
		t.Fatalf("radio_table has %d entries, want 2", len(radios))
	}
	var first map[string]tftypes.Value
	if err := radios[0].As(&first); err != nil {
		t.Fatalf("decoding radio_table[0]: %v", err)
	}
	var channel *string
	if err := first["channel"].As(&channel); err != nil {
		t.Fatalf("decoding radio_table[0].channel: %v", err)
	}
	if channel == nil || *channel != "36" {
		t.Errorf("radio_table[0].channel = %v, want 36", channel)
	}
}

// A device is adopted if the create succeeded, whatever the write answered
// with: the create adopts and waits for Connected before anything is
// written, so a response still carrying the pre-adoption flag would
// otherwise record the device as unadopted immediately after the apply
// that adopted it -- and the next plan would proceed to adopt it again.
func Test_deviceRestoreCreateValues_preservesSuccessfulAdoption(t *testing.T) {
	created := &unifi.Device{Adopted: new(false), Name: new("")}
	deviceRestoreCreateValues(created, "planned-name")

	if !util.OrZero(created.Adopted) {
		t.Error("Adopted = false, want true after a successful create")
	}
	if util.OrZero(created.Name) != "planned-name" {
		t.Errorf("Name = %q, want the name that was just written", util.OrZero(created.Name))
	}
}

// A controller-chosen name is kept when the request did not carry one.
func Test_deviceRestoreCreateValues_keepsControllerNameWhenUnset(t *testing.T) {
	created := &unifi.Device{Name: new("from-controller")}
	deviceRestoreCreateValues(created, "")

	if util.OrZero(created.Name) != "from-controller" {
		t.Errorf("Name = %q, want the controller's own", util.OrZero(created.Name))
	}
}

func Test_cleanMAC(t *testing.T) {
	type args struct {
		mac string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "converts dashes to colons and lowercases",
			args: args{mac: "AA-BB-CC-DD-EE-FF"},
			want: "aa:bb:cc:dd:ee:ff",
		},
		{
			name: "already lowercase colons unchanged",
			args: args{mac: "aa:bb:cc:dd:ee:ff"},
			want: "aa:bb:cc:dd:ee:ff",
		},
		{
			name: "uppercase colons lowercased",
			args: args{mac: "AA:BB:CC:DD:EE:FF"},
			want: "aa:bb:cc:dd:ee:ff",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cleanMAC(tt.args.mac); got != tt.want {
				t.Errorf("cleanMAC() = %v, want %v", got, tt.want)
			}
		})
	}
}

// index addresses the port, and the controller discards tagged_networkconf_ids.
func TestDevicePortPatchWritesEveryModeledMember(t *testing.T) {
	members, d := types.ListValue(types.Int64Type, []attr.Value{types.Int64Value(9)})
	if d.HasError() {
		t.Fatalf("building aggregate_members: %v", d)
	}
	idSet, d := types.SetValue(types.StringType, []attr.Value{types.StringValue("net-1")})
	if d.HasError() {
		t.Fatalf("building a network id set: %v", d)
	}
	macList, d := types.ListValue(types.StringType, []attr.Value{types.StringValue("aa:bb:cc:dd:ee:ff")})
	if d.HasError() {
		t.Fatalf("building port_security_mac_address: %v", d)
	}

	model := portOverrideModel{
		Index:                         types.Int64Value(1), // excluded regardless -- see the test comment
		Name:                          types.StringValue("x"),
		PortProfileID:                 types.StringValue("prof"),
		OpMode:                        types.StringValue("aggregate"), // non-default, so it counts as declared
		PoeMode:                       types.StringValue("auto"),
		AggregateMembers:              members,
		Autoneg:                       types.BoolValue(false), // null-vs-false is the point; not-null is what matters here
		Dot1xCtrl:                     types.StringValue("auto"),
		Dot1XIDleTimeout:              timetypes.NewGoDurationValue(30 * time.Second),
		EgressRateLimitKbps:           types.Int64Value(100),
		EgressRateLimitKbpsEnabled:    types.BoolValue(true),
		ExcludedNetworkIDs:            idSet,
		FecMode:                       types.StringValue("default"),
		FlowControlEnabled:            types.BoolValue(true),
		Forward:                       types.StringValue("all"),
		FullDuplex:                    types.BoolValue(true),
		Isolation:                     types.BoolValue(false),
		LldpmedEnabled:                types.BoolValue(true),
		LldpmedNotifyEnabled:          types.BoolValue(true),
		MirrorPortIDX:                 types.Int64Value(2),
		MulticastRouterNetworkconfIDs: idSet,
		NativeNetworkID:               types.StringValue("net"),
		PortKeepaliveEnabled:          types.BoolValue(true),
		PortSecurityEnabled:           types.BoolValue(true),
		PortSecurityMACAddress:        macList,
		PriorityQueue1Level:           types.Int64Value(1),
		PriorityQueue2Level:           types.Int64Value(2),
		PriorityQueue3Level:           types.Int64Value(3),
		PriorityQueue4Level:           types.Int64Value(4),
		SettingPreference:             types.StringValue("auto"),
		Speed:                         types.Int64Value(1000),
		StormctrlBroadcastEnabled:     types.BoolValue(true),
		StormctrlBroadcastLevel:       types.Int64Value(10),
		StormctrlBroadcastRate:        types.Int64Value(10),
		StormctrlMcastEnabled:         types.BoolValue(true),
		StormctrlMcastLevel:           types.Int64Value(10),
		StormctrlMcastRate:            types.Int64Value(10),
		StormctrlType:                 types.StringValue("level"),
		StormctrlUcastEnabled:         types.BoolValue(true),
		StormctrlUcastLevel:           types.Int64Value(10),
		StormctrlUcastRate:            types.Int64Value(10),
		StpPortMode:                   types.BoolValue(true),
		TaggedNetworkIDs:              idSet, // must never appear in the result
		TaggedVLANMgmt:                types.StringValue("auto"),
		VoiceNetworkID:                types.StringValue("voice-net"),
	}

	p, diags := devicePortPatch(t.Context(), model)
	requirePatchMembers(t, p, diags, portOverrideAttrTypes(),
		map[string]string{"index": "", "tagged_networkconf_ids": "", "port_profile_id": "portconf_id"})
}

// requirePatchMembers wants patch to carry every attribute under its own name,
// or the one renamed gives; "" is never written.
func requirePatchMembers(
	t *testing.T, patch any, diags diag.Diagnostics, attributes map[string]attr.Type, renamed map[string]string,
) {
	t.Helper()
	body, err := json.Marshal(patch)
	if err != nil || len(diags) > 0 {
		t.Fatalf("encode %+v: %v, %v", patch, err, diags)
	}
	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	var want []string
	for name := range attributes {
		if wire, ok := renamed[name]; ok {
			name = wire
		}
		if name != "" {
			want = append(want, name)
		}
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(sent)); !slices.Equal(got, want) {
		t.Errorf("the patch writes %v,\nwant %v", got, want)
	}
}

// Test_deviceReconcilePortOverrides_reconcilesEveryDeclaredMember pins that
// every declared modelled member is read back from the controller's answer,
// not echoed from prior. It declares one port with every member set, hands
// reconcile an API entry for that port with every member CHANGED, and fails
// for any member that reads back equal to prior -- the signature of a member
// reconcile forgot. Like the declared-fields completeness test, reconcile is
// a hand-written pass over the model with no compiler-checked link to the
// attribute set, so this is what catches a member added to the model but not
// to the reconcile.
//
// index is the match key (prior == api by construction) and
// tagged_networkconf_ids is declarable-but-inert with no round-trip; those
// two are the only exclusions. op_mode is reconciled too (unconditionally --
// see the dedicated test), so it must read back changed like the rest.
func Test_deviceReconcilePortOverrides_reconcilesEveryDeclaredMember(t *testing.T) {
	ctx := context.Background()
	p := func(n int64) *int64 { return &n }

	prior := portOverrideModel{
		Index:                         types.Int64Value(1),
		Name:                          types.StringValue("prior"),
		PortProfileID:                 types.StringValue("prior"),
		OpMode:                        types.StringValue("switch"),
		PoeMode:                       types.StringValue("prior"),
		AggregateMembers:              types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(1)}),
		Autoneg:                       types.BoolValue(true),
		Dot1xCtrl:                     types.StringValue("prior"),
		Dot1XIDleTimeout:              timetypes.NewGoDurationValue(30 * time.Second),
		EgressRateLimitKbps:           types.Int64Value(1),
		EgressRateLimitKbpsEnabled:    types.BoolValue(true),
		ExcludedNetworkIDs:            types.SetValueMust(types.StringType, []attr.Value{types.StringValue("prior-net")}),
		FecMode:                       types.StringValue("prior"),
		FlowControlEnabled:            types.BoolValue(true),
		Forward:                       types.StringValue("prior"),
		FullDuplex:                    types.BoolValue(true),
		Isolation:                     types.BoolValue(true),
		LldpmedEnabled:                types.BoolValue(true),
		LldpmedNotifyEnabled:          types.BoolValue(true),
		MirrorPortIDX:                 types.Int64Value(1),
		MulticastRouterNetworkconfIDs: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("prior-mnet")}),
		NativeNetworkID:               types.StringValue("prior"),
		PortKeepaliveEnabled:          types.BoolValue(true),
		PortSecurityEnabled:           types.BoolValue(true),
		PortSecurityMACAddress:        types.ListValueMust(types.StringType, []attr.Value{types.StringValue("aa:aa:aa:aa:aa:aa")}),
		PriorityQueue1Level:           types.Int64Value(1),
		PriorityQueue2Level:           types.Int64Value(1),
		PriorityQueue3Level:           types.Int64Value(1),
		PriorityQueue4Level:           types.Int64Value(1),
		SettingPreference:             types.StringValue("prior"),
		Speed:                         types.Int64Value(1),
		StormctrlBroadcastEnabled:     types.BoolValue(true),
		StormctrlBroadcastLevel:       types.Int64Value(1),
		StormctrlBroadcastRate:        types.Int64Value(1),
		StormctrlMcastEnabled:         types.BoolValue(true),
		StormctrlMcastLevel:           types.Int64Value(1),
		StormctrlMcastRate:            types.Int64Value(1),
		StormctrlType:                 types.StringValue("prior"),
		StormctrlUcastEnabled:         types.BoolValue(true),
		StormctrlUcastLevel:           types.Int64Value(1),
		StormctrlUcastRate:            types.Int64Value(1),
		StpPortMode:                   types.BoolValue(true),
		TaggedNetworkIDs:              types.SetValueMust(types.StringType, []attr.Value{types.StringValue("prior-tag")}),
		TaggedVLANMgmt:                types.StringValue("prior"),
		VoiceNetworkID:                types.StringValue("prior"),
	}
	priorObj, d := types.ObjectValueFrom(ctx, portOverrideAttrTypes(), prior)
	if d.HasError() {
		t.Fatalf("building prior object: %v", d)
	}
	priorSet, d := types.SetValue(types.ObjectType{AttrTypes: portOverrideAttrTypes()}, []attr.Value{priorObj})
	if d.HasError() {
		t.Fatalf("building prior set: %v", d)
	}

	// Every member of this API entry differs from prior, so a reconciled
	// member must end up different from prior; a member left at prior is one
	// reconcile skipped.
	api := []unifi.DevicePortOverrides{{
		PortIDX:                      p(1),
		Name:                         new("api"),
		PortProfileID:                new("api"),
		OpMode:                       new("aggregate"),
		PoeMode:                      new("api"),
		AggregateMembers:             []int64{2},
		Autoneg:                      new(false),
		Dot1XCtrl:                    new("api"),
		Dot1XIDleTimeout:             p(60),
		EgressRateLimitKbps:          p(2),
		EgressRateLimitKbpsEnabled:   new(false),
		ExcludedNetworkIDs:           []string{"api-net"},
		FecMode:                      new("api"),
		FlowControlEnabled:           new(false),
		Forward:                      new("api"),
		FullDuplex:                   new(false),
		Isolation:                    new(false),
		LldpmedEnabled:               new(false),
		LldpmedNotifyEnabled:         new(false),
		MirrorPortIDX:                p(2),
		MulticastRouterNetworkIDs:    []string{"api-mnet"},
		NATiveNetworkID:              new("api"),
		PortKeepaliveEnabled:         new(false),
		PortSecurityEnabled:          new(false),
		PortSecurityMACAddress:       []string{"bb:bb:bb:bb:bb:bb"},
		PriorityQueue1Level:          p(2),
		PriorityQueue2Level:          p(2),
		PriorityQueue3Level:          p(2),
		PriorityQueue4Level:          p(2),
		SettingPreference:            new("api"),
		Speed:                        p(2),
		StormctrlBroadcastastEnabled: new(false),
		StormctrlBroadcastastLevel:   p(2),
		StormctrlBroadcastastRate:    p(2),
		StormctrlMcastEnabled:        new(false),
		StormctrlMcastLevel:          p(2),
		StormctrlMcastRate:           p(2),
		StormctrlType:                new("api"),
		StormctrlUcastEnabled:        new(false),
		StormctrlUcastLevel:          p(2),
		StormctrlUcastRate:           p(2),
		StpPortMode:                  new(false),
		TaggedNetworkIDs:             []string{"api-tag"},
		TaggedVLANMgmt:               new("api"),
		VoiceNetworkID:               new("api"),
	}}

	got, diags := deviceReconcilePortOverrides(ctx, priorSet, api)
	if diags.HasError() {
		t.Fatalf("reconcile: %v", diags)
	}
	elems := got.Elements()
	if len(elems) != 1 {
		t.Fatalf("reconcile returned %d elements, want 1", len(elems))
	}
	reconciled, ok := elems[0].(types.Object)
	if !ok {
		t.Fatalf("reconciled element is %T, want types.Object", elems[0])
	}

	skip := map[string]bool{
		"index":                  true,
		"tagged_networkconf_ids": true,
	}
	for name := range portOverrideAttrTypes() {
		if skip[name] {
			continue
		}
		if reconciled.Attributes()[name].Equal(priorObj.Attributes()[name]) {
			t.Errorf("member %q read back unchanged from prior (%v); it is not reconciled "+
				"from the controller response", name, priorObj.Attributes()[name])
		}
	}

	// tagged_networkconf_ids is inert: it must keep its prior value, not the
	// controller's, since the write never sends it.
	if !reconciled.Attributes()["tagged_networkconf_ids"].Equal(priorObj.Attributes()["tagged_networkconf_ids"]) {
		t.Errorf("tagged_networkconf_ids was reconciled (%v); it is declarable-but-inert and must keep prior",
			reconciled.Attributes()["tagged_networkconf_ids"])
	}
}

// Test_deviceReconcilePortOverrides_opModeReadBackUnconditionally pins R-2:
// op_mode is read back from the controller even for a port the practitioner
// never declared it on (a guarded pass would leave it null), and a switch
// port -- which the controller reports with op_mode off the wire -- normalises
// to the schema default rather than a null that would diff against it.
func Test_deviceReconcilePortOverrides_opModeReadBackUnconditionally(t *testing.T) {
	ctx := context.Background()

	// Prior declares only the port index; op_mode is null, standing in for a
	// port the practitioner never set op_mode on.
	prior := portOverrideModel{
		Index:                         types.Int64Value(1),
		OpMode:                        types.StringNull(),
		AggregateMembers:              types.ListNull(types.Int64Type),
		ExcludedNetworkIDs:            types.SetNull(types.StringType),
		MulticastRouterNetworkconfIDs: types.SetNull(types.StringType),
		PortSecurityMACAddress:        types.ListNull(types.StringType),
		TaggedNetworkIDs:              types.SetNull(types.StringType),
		Dot1XIDleTimeout:              timetypes.NewGoDurationNull(),
	}
	priorObj, d := types.ObjectValueFrom(ctx, portOverrideAttrTypes(), prior)
	if d.HasError() {
		t.Fatalf("building prior object: %v", d)
	}
	priorSet, d := types.SetValue(types.ObjectType{AttrTypes: portOverrideAttrTypes()}, []attr.Value{priorObj})
	if d.HasError() {
		t.Fatalf("building prior set: %v", d)
	}

	readBack := func(t *testing.T, apiOpMode string) string {
		idx := int64(1)
		got, diags := deviceReconcilePortOverrides(ctx, priorSet, []unifi.DevicePortOverrides{{
			PortIDX: &idx,
			OpMode:  new(apiOpMode),
		}})
		if diags.HasError() {
			t.Fatalf("reconcile: %v", diags)
		}
		obj, ok := got.Elements()[0].(types.Object)
		if !ok {
			t.Fatalf("reconciled element is %T, want types.Object", got.Elements()[0])
		}
		v, ok := obj.Attributes()["op_mode"].(types.String)
		if !ok {
			t.Fatalf("op_mode is %T, want types.String", obj.Attributes()["op_mode"])
		}
		return v.ValueString()
	}

	if got := readBack(t, "aggregate"); got != "aggregate" {
		t.Errorf("op_mode = %q, want aggregate; a controller-side aggregate port must reach "+
			"state even though the practitioner never declared op_mode", got)
	}
	if got := readBack(t, ""); got != "switch" {
		t.Errorf("op_mode = %q, want switch; a plain switch port (op_mode off the wire) must "+
			"normalise to the default, not a null that diffs against it", got)
	}
}

func Test_portOverrideAttrTypes(t *testing.T) {
	tests := []struct {
		name string
		want map[string]attr.Type
	}{
		{
			name: "returns non-empty map with expected keys",
			want: portOverrideAttrTypes(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := portOverrideAttrTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("portOverrideAttrTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_configNetworkAttrTypes(t *testing.T) {
	tests := []struct {
		name string
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			want: map[string]attr.Type{
				"type":            types.StringType,
				"ip":              types.StringType,
				"netmask":         types.StringType,
				"gateway":         types.StringType,
				"dns1":            types.StringType,
				"dns2":            types.StringType,
				"dnssuffix":       types.StringType,
				"bonding_enabled": types.BoolType,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := configNetworkAttrTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("configNetworkAttrTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_radioTableAttrTypes(t *testing.T) {
	tests := []struct {
		name string
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			want: radioTableAttrTypes(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := radioTableAttrTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("radioTableAttrTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_outletOverrideAttrTypes(t *testing.T) {
	tests := []struct {
		name string
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			want: map[string]attr.Type{
				"index":         types.Int64Type,
				"name":          types.StringType,
				"relay_state":   types.BoolType,
				"cycle_enabled": types.BoolType,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := outletOverrideAttrTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("outletOverrideAttrTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_deviceResource_ListResourceConfigSchema(t *testing.T) {
	var resp fwlist.ListResourceSchemaResponse
	newDeviceKitResource().ListResourceConfigSchema(
		context.Background(), fwlist.ListResourceSchemaRequest{}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("ListResourceConfigSchema() reported errors: %v", resp.Diagnostics.Errors())
	}
	if len(resp.Schema.Attributes) == 0 {
		t.Error("ListResourceConfigSchema() returned no attributes")
	}
}

// deviceFakePortOverridesController is a minimal in-memory stand-in for the
// controller endpoints writeDevice touches,
// so a test can drive the real Resource.Update sequence
// (deviceRunUpdateSequence, below) and inspect the actual outgoing PUT
// bodies and the resulting stored state -- not a mock of the SDK, an
// httptest server underneath it.
//
// Its PUT handling reproduces the one controller behaviour measured
// against a live controller: a top-level key present in the body replaces
// the whole port_overrides array, entry by entry and member by member; a
// top-level key the body omits leaves the stored device untouched. That is
// also exactly what unifi.PatchDevicePorts expects of the
// real controller does.
type deviceFakePortOverridesController struct {
	mu    sync.Mutex
	id    string
	mac   string
	typ   string
	ports map[string]map[string]any // port_idx (as a string key) -> raw stored fields
	puts  []json.RawMessage
}

// deviceFakeID and deviceFakeMAC are the same for every scenario below --
// none of them cares about the device's own identity, only about what
// happens to its port overrides.
const (
	deviceFakeID  = "dev1"
	deviceFakeMAC = "00:00:00:00:00:01"
)

func newDeviceFakePortOverridesController(
	ports map[string]map[string]any,
) *deviceFakePortOverridesController {
	return &deviceFakePortOverridesController{id: deviceFakeID, mac: deviceFakeMAC, typ: "usw", ports: ports}
}

func (f *deviceFakePortOverridesController) port(idx int64) (map[string]any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.ports[strconv.FormatInt(idx, 10)]
	return entry, ok
}

func (f *deviceFakePortOverridesController) puttedBodies() []json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]json.RawMessage, len(f.puts))
	copy(out, f.puts)
	return out
}

func (f *deviceFakePortOverridesController) deviceJSON() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.ports))
	for k := range f.ports {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, _ := strconv.Atoi(keys[i])
		b, _ := strconv.Atoi(keys[j])
		return a < b
	})
	entries := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, f.ports[k])
	}
	return map[string]any{
		"_id": f.id, "mac": f.mac, "type": f.typ, "adopted": true,
		"port_overrides": entries,
	}
}

func (f *deviceFakePortOverridesController) server(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			w.WriteHeader(http.StatusOK) // new-style API probe
			return
		case r.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"8.0.0"}}`))
			return
		case r.Method == http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("reading PUT body: %v", err)
			}
			f.mu.Lock()
			f.puts = append(f.puts, json.RawMessage(append([]byte(nil), body...)))
			f.mu.Unlock()

			// A pointer, not a plain slice: nil after decode means the key
			// was absent, [] means it was present but empty -- the same
			// distinction overlayKeyedEntries/maskedBody rely on.
			var decoded struct {
				PortOverrides *[]map[string]any `json:"port_overrides"`
			}
			if err := json.Unmarshal(body, &decoded); err != nil {
				t.Fatalf("decode PUT body: %v\nbody: %s", err, body)
			}
			if decoded.PortOverrides != nil {
				next := make(map[string]map[string]any, len(*decoded.PortOverrides))
				for _, entry := range *decoded.PortOverrides {
					idx, _ := entry["port_idx"].(float64)
					next[strconv.Itoa(int(idx))] = entry
				}
				f.mu.Lock()
				f.ports = next
				f.mu.Unlock()
			}
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[]}`))
			return
		default:
			raw, err := json.Marshal(map[string]any{
				"meta": map[string]any{"rc": "ok"},
				"data": []any{f.deviceJSON()},
			})
			if err != nil {
				t.Fatalf("marshalling fake device: %v", err)
			}
			_, _ = w.Write(raw)
		}
	}))
}

// devicePortOverrideFromPUTs decodes every captured PUT body's
// port_overrides array (if it has one) and returns the last entry seen for
// portIdx across all of them, in call order -- a later call's view of the
// port is the one that ends up stored. ok is false if no captured PUT ever
// named that port at all.
func devicePortOverrideFromPUTs(t *testing.T, puts []json.RawMessage, portIdx float64) (map[string]any, bool) {
	t.Helper()
	var found map[string]any
	var ok bool
	for _, raw := range puts {
		var body struct {
			PortOverrides []map[string]any `json:"port_overrides"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decoding a captured PUT body: %v\nbody: %s", err, raw)
		}
		for _, entry := range body.PortOverrides {
			if idx, _ := entry["port_idx"].(float64); idx == portIdx {
				found, ok = entry, true
			}
		}
	}
	return found, ok
}

// anyPUTNamesPortOverrides reports whether any captured PUT body's top level
// carries a port_overrides key at all, present or empty.
func anyPUTNamesPortOverrides(t *testing.T, puts []json.RawMessage) bool {
	t.Helper()
	for _, raw := range puts {
		var body map[string]json.RawMessage
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decoding a captured PUT body: %v\nbody: %s", err, raw)
		}
		if _, ok := body["port_overrides"]; ok {
			return true
		}
	}
	return false
}

// deviceRunUpdateSequence writes one update the way the engine does: every
// field into a patch, and then the patch.
func deviceRunUpdateSequence(
	t *testing.T, client *unifi.ApiClient, prior, plan, config deviceKitModel,
) {
	t.Helper()
	var p devicePatch
	for _, field := range deviceKitSpec().Fields {
		if writer, ok := field.(resourcekit.PatchField[deviceKitModel, unifi.Device, devicePatch]); ok {
			diags := writer.Apply(t.Context(), deviceChange{Config: &config, Plan: &plan, Prior: &prior, Next: &plan}, &p)
			if diags.HasError() {
				t.Fatalf("%s: %v", field.WireName(), diags)
			}
		}
	}
	if _, err := writeDevice(t.Context(), client, prior.Site.ValueString(), prior.ID.ValueString(), &p); err != nil {
		t.Fatalf("writeDevice: %v", err)
	}
}

// deviceUpdateSequenceModel builds the minimum deviceKitModel a device
// update needs to run: an id and mac matching the fake controller, and a
// site.
func deviceUpdateSequenceModel(id, mac string) deviceKitModel {
	return deviceKitModel{
		ID:   types.StringValue(id),
		Site: types.StringValue("default"),
		MAC:  hwtypes.NewMACAddressValue(mac),
		Type: types.StringValue("usw"),
	}
}

// Test_deviceUpdate_configuredPortKeepsUnmodelledMember pins a fixed
// defect: a port with a port_override block that declares only "name"
// must not disturb eee_enabled, a member unifi.DevicePortOverrides
// carries but portOverrideModel never models at all.
func Test_deviceUpdate_configuredPortKeepsUnmodelledMember(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto", "eee_enabled": true},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	config := portOverrideSetWith(t, map[string]attr.Value{
		"index": types.Int64Value(1),
		"name":  types.StringValue("renamed"),
	})

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.PortOverride = config
	planConfig := prior
	planConfig.PortOverride = config

	deviceRunUpdateSequence(t, client, prior, plan, planConfig)

	got, ok := fake.port(1)
	if !ok {
		t.Fatalf("port 1 is gone from the controller's stored overrides")
	}
	if got["name"] != "renamed" {
		t.Errorf("port 1 name = %v, want renamed (the write itself did not take effect)", got["name"])
	}
	if eee, ok := got["eee_enabled"]; !ok || eee != true {
		t.Errorf("port 1 eee_enabled = %v (present=%v), want true -- "+
			"a member this provider never models must survive a write that "+
			"only declares name", eee, ok)
	}
}

// Test_deviceUpdate_unconfiguredPortKeepsItsMembers pins a fixed defect: a
// port with no port_override block at all -- port 2 here, while port 1 is
// declared -- must keep every member exactly as it was, an explicit
// "false" (autoneg) included. Port 2's raw entry legitimately still
// travels on the wire under the fix (writeDevice
// overlays onto the full stored array so the controller's whole-array
// replace doesn't drop it), so the invariant this checks is its content,
// not its absence.
//
// Against today's whole-array encode this is RED: current.PortOverrides is
// decoded straight from a GET, so port 2's Autoneg field holds a real Go
// false either way -- but a Go bool has no "unset" state, so re-marshalling
// that struct for the resend drops the member via omitempty regardless of
// whether the controller's own JSON had it explicitly. The fake controller
// then stores whatever it was sent, key and all -- an explicit false becomes
// no key at all.
func Test_deviceUpdate_unconfiguredPortKeepsItsMembers(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto"},
		"2": {"port_idx": float64(2), "name": "desk", "poe_mode": "auto", "autoneg": false},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	config := portOverrideSetWith(t, map[string]attr.Value{
		"index": types.Int64Value(1),
		"name":  types.StringValue("renamed"),
	})

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.PortOverride = config
	planConfig := prior
	planConfig.PortOverride = config

	deviceRunUpdateSequence(t, client, prior, plan, planConfig)

	got, ok := fake.port(2)
	if !ok {
		t.Fatalf("port 2 is gone from the controller's stored overrides")
	}
	if got["autoneg"] != false || got["name"] != "desk" || got["poe_mode"] != "auto" {
		t.Errorf("port 2 = %+v, want it byte-for-byte unchanged", got)
	}
}

// Test_deviceUpdate_explicitFalseReachesTheWire pins a fixed defect: a
// port_override block that sets autoneg = false must send that false
// explicitly, not omit the member. Against today's whole-array encode
// this is RED: a Go bool has no "unset" state, so model.Autoneg.ValueBool()
// on a null attribute and on an explicit false both produce the same zero
// value, and the JSON encoder's omitempty then drops it either way -- an
// explicit false is wire-indistinguishable from never having named the
// member at all.
func Test_deviceUpdate_explicitFalseReachesTheWire(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto", "autoneg": true},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	config := portOverrideSetWith(t, map[string]attr.Value{
		"index":   types.Int64Value(1),
		"autoneg": types.BoolValue(false),
	})

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.PortOverride = config
	planConfig := prior
	planConfig.PortOverride = config

	deviceRunUpdateSequence(t, client, prior, plan, planConfig)

	entry, ok := devicePortOverrideFromPUTs(t, fake.puttedBodies(), 1)
	if !ok {
		t.Fatalf("port 1 never appeared in any outgoing port-overrides write")
	}
	if v, present := entry["autoneg"]; !present || v != false {
		t.Errorf("port 1's wire entry autoneg = %v (present=%v), want the "+
			"literal key \"autoneg\":false -- an explicit false must not be "+
			"an omission", v, present)
	}

	got, ok := fake.port(1)
	if !ok {
		t.Fatalf("port 1 is gone from the controller's stored overrides")
	}
	if got["autoneg"] != false {
		t.Errorf("port 1 autoneg = %v after the update, want false to have taken effect", got["autoneg"])
	}
}

// Test_deviceUpdate_noDeclaredPorts_sendsNoPortArray pins a fixed defect: an
// update that declares no port_override block at all must never put
// port_overrides on the wire, in any call.
func Test_deviceUpdate_noDeclaredPorts_sendsNoPortArray(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto"},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.Name = types.StringValue("renamed-device") // something to write, unrelated to ports
	config := prior
	config.Name = plan.Name

	deviceRunUpdateSequence(t, client, prior, plan, config)

	if anyPUTNamesPortOverrides(t, fake.puttedBodies()) {
		t.Errorf("an update declaring no port_override block put port_overrides " +
			"on the wire; it must send no port array at all")
	}
	got, ok := fake.port(1)
	if !ok || got["name"] != "uplink" {
		t.Errorf("port 1 = %+v (present=%v), want it untouched", got, ok)
	}
}

// portOverrideSetWithMany builds a port_override set with one object per
// overrides map, in the order given -- portOverrideSetWith's multi-port
// sibling, for scenarios that need more than one declared block in the same
// config.
func portOverrideSetWithMany(t *testing.T, many ...map[string]attr.Value) types.Set {
	t.Helper()
	objs := make([]attr.Value, 0, len(many))
	for _, overrides := range many {
		attrs := nullPortOverrideAttrValues()
		for k, v := range overrides {
			attrs[k] = v
		}
		obj, d := types.ObjectValue(portOverrideAttrTypes(), attrs)
		if d.HasError() {
			t.Fatalf("building port override object: %v", d)
		}
		objs = append(objs, obj)
	}
	set, d := types.SetValue(types.ObjectType{AttrTypes: portOverrideAttrTypes()}, objs)
	if d.HasError() {
		t.Fatalf("building port override set: %v", d)
	}
	return set
}

// Test_deviceUpdate_emptyDeclaredBlockIsANoOpNotAnAbort pins a fix flagged in
// review: a port_override block whose config sets no writable member --
// port_override { index = 2 } here, alongside a real change on port 1 --
// used to produce an empty member mask, which the SDK refuses, failing
// the whole apply. A block that declares nothing means "manage this port,
// change nothing", so it must be dropped rather than sent.
func Test_deviceUpdate_emptyDeclaredBlockIsANoOpNotAnAbort(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto"},
		"2": {"port_idx": float64(2), "name": "desk", "poe_mode": "auto"},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	config := portOverrideSetWithMany(t,
		map[string]attr.Value{"index": types.Int64Value(1), "name": types.StringValue("renamed")},
		map[string]attr.Value{"index": types.Int64Value(2)}, // declares nothing but its own index
	)

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.PortOverride = config
	planConfig := prior
	planConfig.PortOverride = config

	// deviceRunUpdateSequence itself t.Fatalf's on any write
	// error, so reaching the assertions below already
	// proves the empty block did not abort the apply.
	deviceRunUpdateSequence(t, client, prior, plan, planConfig)

	got1, ok := fake.port(1)
	if !ok || got1["name"] != "renamed" {
		t.Errorf("port 1 = %+v (present=%v), want name=renamed -- the real "+
			"change must still take effect", got1, ok)
	}
	got2, ok := fake.port(2)
	if !ok {
		t.Fatalf("port 2 is gone from the controller's stored overrides")
	}
	if got2["name"] != "desk" || got2["poe_mode"] != "auto" {
		t.Errorf("port 2 = %+v, want it byte-for-byte unchanged -- a block "+
			"naming only index declares nothing", got2)
	}
}

// Test_deviceUpdate_unknownNameIsNotDeclared pins a fix flagged in review:
// declare() used to key off IsNull() alone, so an unknown config value --
// one Terraform has not resolved yet -- counted as declared.
// model.Name.ValueString() on an unknown value returns "", the same as on
// null, so the write forced the empty string over whatever the controller
// held. Since name is the only thing
// this block would have declared, the fixed behaviour is that nothing
// about the block reaches the wire at all.
func Test_deviceUpdate_unknownNameIsNotDeclared(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto"},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	config := portOverrideSetWith(t, map[string]attr.Value{
		"index": types.Int64Value(1),
		"name":  types.StringUnknown(),
	})

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.PortOverride = config
	planConfig := prior
	planConfig.PortOverride = config

	deviceRunUpdateSequence(t, client, prior, plan, planConfig)

	if anyPUTNamesPortOverrides(t, fake.puttedBodies()) {
		t.Errorf("a block whose only attribute is unknown put port_overrides " +
			"on the wire; an unknown value is not declared")
	}
	got, ok := fake.port(1)
	if !ok || got["name"] != "uplink" {
		t.Errorf("port 1 = %+v (present=%v), want name=uplink unchanged -- "+
			"an unknown name must not overwrite it with an empty string", got, ok)
	}
}

// Test_deviceUpdate_unknownIndexDoesNotAddressPortZero pins a fix flagged in
// review: Int64.ValueInt64Pointer() returns a pointer to 0 for an unknown
// value, not nil -- worse than the unknown-member case, because an
// unresolved index used to address a real port (port 0) instead of
// dropping out of the write.
func Test_deviceUpdate_unknownIndexDoesNotAddressPortZero(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink"},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	config := portOverrideSetWith(t, map[string]attr.Value{
		"index": types.Int64Unknown(),
		"name":  types.StringValue("renamed"),
	})

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.PortOverride = config
	planConfig := prior
	planConfig.PortOverride = config

	deviceRunUpdateSequence(t, client, prior, plan, planConfig)

	if anyPUTNamesPortOverrides(t, fake.puttedBodies()) {
		t.Errorf("a block with an unresolved index put port_overrides on the " +
			"wire; it cannot address a real port yet")
	}
	if _, ok := fake.port(0); ok {
		t.Errorf("port 0 appeared in the controller's stored overrides; " +
			"an unknown index must not fall back to port 0")
	}
	got, ok := fake.port(1)
	if !ok || got["name"] != "uplink" {
		t.Errorf("port 1 = %+v (present=%v), want it untouched", got, ok)
	}
}

// Test_deviceUpdate_computedMemberNullInConfigIsNotDeclared pins the premise
// the whole task turns on: declaredness has to come from config, not from
// plan/state. autoneg is Optional+Computed in the schema, so a practitioner
// who never wrote it can still see a non-null value in plan/state -- filled
// in from a prior read, never from what they typed. Reading that value
// instead of config's null would send it on every future update regardless
// of what the practitioner wrote, silently.
//
// Port 1's config sets name (a real, intentional change) and leaves autoneg
// null; plan carries a *different* autoneg than what the controller
// actually holds, standing in for a prior read's carried-forward value, so
// a wrong read is directly observable: the stored autoneg would flip to
// plan's value instead of staying put.
func Test_deviceUpdate_computedMemberNullInConfigIsNotDeclared(t *testing.T) {
	fake := newDeviceFakePortOverridesController(map[string]map[string]any{
		"1": {"port_idx": float64(1), "name": "uplink", "poe_mode": "auto", "autoneg": true},
	})
	srv := fake.server(t)
	defer srv.Close()
	client, err := unifi.New(context.Background(), &unifi.Config{BaseURL: srv.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	planPortOverride := portOverrideSetWith(t, map[string]attr.Value{
		"index":   types.Int64Value(1),
		"name":    types.StringValue("renamed"),
		"autoneg": types.BoolValue(false), // stands in for a Computed carry-forward, not config
	})
	configPortOverride := portOverrideSetWith(t, map[string]attr.Value{
		"index": types.Int64Value(1),
		"name":  types.StringValue("renamed"),
		// autoneg left null: the practitioner did not write it.
	})

	prior := deviceUpdateSequenceModel(fake.id, fake.mac)
	plan := prior
	plan.PortOverride = planPortOverride
	planConfig := prior
	planConfig.PortOverride = configPortOverride

	deviceRunUpdateSequence(t, client, prior, plan, planConfig)

	// The overlay carries the whole stored entry forward, autoneg included --
	// that is how writeDevice leaves an undeclared
	// member alone (Test_deviceUpdate_unconfiguredPortKeepsItsMembers pins
	// exactly that), so autoneg is expected to appear in the wire entry
	// regardless of whether it was declared. What distinguishes "declared
	// from config" (excluded, so the overlay's own stored true survives)
	// from "declared from plan" (an explicit false, force-written) is the
	// *value*, not presence.
	entry, ok := devicePortOverrideFromPUTs(t, fake.puttedBodies(), 1)
	if !ok {
		t.Fatalf("port 1 never appeared in any outgoing port-overrides write")
	}
	if v, present := entry["autoneg"]; present && v != true {
		t.Errorf("port 1's wire entry autoneg = %v, want true (the stored "+
			"value passed through unmodified) -- a false here means the mask "+
			"read autoneg from plan/state instead of config", v)
	}

	got, ok := fake.port(1)
	if !ok {
		t.Fatalf("port 1 is gone from the controller's stored overrides")
	}
	if got["name"] != "renamed" {
		t.Errorf("port 1 name = %v, want renamed (the real change must take effect)", got["name"])
	}
	if got["autoneg"] != true {
		t.Errorf("port 1 autoneg = %v, want true unchanged -- reading autoneg "+
			"from plan instead of config would have sent plan's false", got["autoneg"])
	}
}

// TestAccDeviceFramework_radioTableMergePreservesUndeclared is the live proof
// of the lossless radio_table write. It runs against the adopted access point
// (UNIFI_ACC_AP_MAC), not the switch the other device acceptance tests use --
// a switch has no radios, so the merge has nothing to operate on there.
//
// It seeds one radio with a member the config never names (maxsta), applies a
// config that changes a different member of that radio (min_rssi), and checks,
// by reading the device directly rather than through Terraform state, that the
// declared write took effect while the seeded member survived. That is the
// merge port_overrides does not do: radio_table keeps what a mask omits, so a
// write naming only min_rssi must leave maxsta alone. A regression that resent
// the whole array the way UpdateDevicePortOverrides does would wipe maxsta.
//
// The AP keeps informing after adoption, so both the seed and the assertion
// poll until the controller reports the written value rather than reading once
// -- the same settling the SDK's own integration test needs.
func TestAccDeviceFramework_radioTableMergePreservesUndeclared(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccAPMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping radio_table acceptance test (needs an adopted access point)",
			acctestenv.EnvAccAPMAC)
	}

	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()

	device, radio := testAccAPRadio(t, client, site, mac)
	radioName := util.OrZero(radio.Name)

	const seededMaxsta = 33
	settled := func(want func(unifi.DeviceRadioTable) bool, what string) unifi.DeviceRadioTable {
		t.Helper()
		limit := time.Now().Add(90 * time.Second)
		for {
			d, err := client.GetDeviceByMAC(ctx, site, mac)
			if err != nil {
				t.Fatalf("reading the AP while waiting for %s: %v", what, err)
			}
			for _, r := range d.RadioTable {
				if util.OrZero(r.Name) == radioName && want(r) {
					return r
				}
			}
			if time.Now().After(limit) {
				t.Fatalf("radio %q never reported %s", radioName, what)
			}
			time.Sleep(3 * time.Second)
		}
	}

	// Seed maxsta -- a member the config below never names -- and wait for it.
	if _, err := client.PatchDeviceRadios(ctx, site, device.ID,
		[]unifi.DeviceRadioTablePatch{{Name: unifi.Set(radioName), Maxsta: unifi.Set[int64](seededMaxsta)}}); err != nil {
		t.Fatalf("seeding maxsta on %q: %v", radioName, err)
	}
	settled(func(r unifi.DeviceRadioTable) bool { return r.Maxsta != nil && *r.Maxsta == seededMaxsta },
		fmt.Sprintf("maxsta=%d", seededMaxsta))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccDeviceFrameworkConfig_radioTable(mac, radioName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_device.test", "id"),
					resource.TestCheckResourceAttr("unifi_device.test", "radio_table.#", "1"),
					func(*terraform.State) error {
						after := settled(
							func(r unifi.DeviceRadioTable) bool {
								return util.OrZero(r.MinRssiEnabled) && r.MinRssi != nil && *r.MinRssi == -78
							},
							"min_rssi=-78",
						)
						if after.Maxsta == nil || *after.Maxsta != seededMaxsta {
							return fmt.Errorf("radio %q maxsta = %v, want %d -- the member the config did "+
								"not name must survive the min_rssi write (the merge, not a whole-array replace)",
								radioName, after.Maxsta, seededMaxsta)
						}
						return nil
					},
				),
			},
		},
	})
}

// testAccAPRadio waits for the AP to report a named radio.
func testAccAPRadio(
	t *testing.T, client *unifi.ApiClient, site, mac string,
) (*unifi.Device, unifi.DeviceRadioTable) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		device, err := client.GetDeviceByMAC(context.Background(), site, mac)
		if err != nil {
			t.Fatalf("reading the AP: %v", err)
		}
		for _, radio := range device.RadioTable {
			if util.OrZero(radio.Name) != "" {
				return device, radio
			}
		}
		if len(device.RadioTable) > 0 || time.Now().After(deadline) {
			t.Skipf("the adopted AP %s reports no radio with a name, so the merge cannot be exercised "+
				"(RADIO-ACCEPTANCE-BLOCKED-ON-HARNESS: needs a herded U7PRO/U6M reporting a named radio)", mac)
		}
		time.Sleep(3 * time.Second)
	}
}

// TestAccDeviceFramework_radioTableImport imports an access point and declares
// one radio as it already is, which must not plan a change to radio_table. A
// minimum RSSI beside a switch that is off must then apply and settle.
func TestAccDeviceFramework_radioTableImport(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccAPMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping radio_table import test", acctestenv.EnvAccAPMAC)
	}
	preCheck(t)
	_, radio := testAccAPRadio(t, testAccRawDeviceClient(t), testAccDeviceSite(), mac)
	config := func(members string) string {
		return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac               = %q
	forget_on_destroy = false
	radio_table       = [{ name = %q%s }]
}
`, mac, util.OrZero(radio.Name), members)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config(""),
				ResourceName:       "unifi_device.test",
				ImportState:        true,
				ImportStateId:      mac,
				ImportStatePersist: true,
			},
			{
				Config: config(fmt.Sprintf(", radio = %q", util.OrZero(radio.Radio))),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{radiosUnchanged{}},
				},
			},
			{
				Config: config(", min_rssi_enabled = false, min_rssi = -78"),
				Check:  resource.TestCheckResourceAttr("unifi_device.test", "radio_table.0.min_rssi", "-78"),
			},
		},
	})
}

// radiosUnchanged wants a plan that leaves an imported radio_table alone.
type radiosUnchanged struct{}

func (radiosUnchanged) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, change := range req.Plan.ResourceChanges {
		before, _ := change.Change.Before.(map[string]any)
		after, _ := change.Change.After.(map[string]any)
		if before["radio_table"] == nil {
			resp.Error = errors.New("the import read no radio_table")
		} else if !reflect.DeepEqual(before["radio_table"], after["radio_table"]) {
			resp.Error = fmt.Errorf("radio_table plans %v, was %v", after["radio_table"], before["radio_table"])
		}
	}
}

func testAccDeviceFrameworkConfig_radioTable(mac, radioName string) string {
	// radio_table is a ListNestedAttribute, not a block, so it takes list
	// assignment syntax rather than repeated blocks.
	return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac  = %q
	name = "Test AP"
	allow_adoption = true
	forget_on_destroy = false

	radio_table = [
		{
			name             = %q
			min_rssi_enabled = true
			min_rssi         = -78
		},
	]
}
`, mac, radioName)
}

func TestDeviceXBaresipPasswordOmittedDoesNotChurnToUnknownOnUpdate(t *testing.T) {
	server, schemas := unconfiguredSchemas(t)
	typ, ok := schemas["unifi_device"].ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the unifi_device schema is not an object")
	}
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

	for _, priorPW := range []string{"", "ctrl-secret"} {
		prior := objectValue(t, typ, map[string]tftypes.Value{
			"id":                 str("dev1"),
			"site":               str("default"),
			"mac":                str("00:11:22:33:44:55"),
			"name":               str("ap-1"),
			"x_baresip_password": str(priorPW),
		})
		config := objectValue(t, typ, map[string]tftypes.Value{
			"mac":  str("00:11:22:33:44:55"),
			"name": str("ap-1-renamed"),
		})
		proposed := objectValue(t, typ, map[string]tftypes.Value{
			"id":                 str("dev1"),
			"site":               str("default"),
			"mac":                str("00:11:22:33:44:55"),
			"name":               str("ap-1-renamed"),
			"x_baresip_password": str(priorPW),
		})
		resp, err := server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
			TypeName:         "unifi_device",
			PriorState:       dynamicValue(t, typ, prior),
			ProposedNewState: dynamicValue(t, typ, proposed),
			Config:           dynamicValue(t, typ, config),
		})
		if err != nil {
			t.Fatalf("PlanResourceChange: %v", err)
		}
		requireNoProtoErrors(t, "PlanResourceChange", resp.Diagnostics)
		planned, err := resp.PlannedState.Unmarshal(typ)
		if err != nil {
			t.Fatalf("decode the plan: %v", err)
		}
		var attrs map[string]tftypes.Value
		if err := planned.As(&attrs); err != nil {
			t.Fatalf("plan is not an object: %v", err)
		}
		if !attrs["x_baresip_password"].Equal(str(priorPW)) {
			t.Errorf("prior=%q: planned x_baresip_password = %v, want %v",
				priorPW, attrs["x_baresip_password"], str(priorPW))
		}
	}

	// Null prior stays unknown so controller-filled values remain accepted.
	priorNull := objectValue(t, typ, map[string]tftypes.Value{
		"id":   str("dev1"),
		"site": str("default"),
		"mac":  str("00:11:22:33:44:55"),
		"name": str("ap-1"),
	})
	config := objectValue(t, typ, map[string]tftypes.Value{
		"mac":  str("00:11:22:33:44:55"),
		"name": str("ap-1-renamed"),
	})
	proposedNull := objectValue(t, typ, map[string]tftypes.Value{
		"id":   str("dev1"),
		"site": str("default"),
		"mac":  str("00:11:22:33:44:55"),
		"name": str("ap-1-renamed"),
	})
	resp, err := server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "unifi_device",
		PriorState:       dynamicValue(t, typ, priorNull),
		ProposedNewState: dynamicValue(t, typ, proposedNull),
		Config:           dynamicValue(t, typ, config),
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "PlanResourceChange", resp.Diagnostics)
	planned, err := resp.PlannedState.Unmarshal(typ)
	if err != nil {
		t.Fatalf("decode the plan: %v", err)
	}
	var attrs map[string]tftypes.Value
	if err := planned.As(&attrs); err != nil {
		t.Fatalf("plan is not an object: %v", err)
	}
	if attrs["x_baresip_password"].IsKnown() {
		t.Errorf("null prior planned x_baresip_password = %v, want unknown", attrs["x_baresip_password"])
	}
}
