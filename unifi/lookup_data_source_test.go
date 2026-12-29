package unifi

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/acctestenv"
	ui "oddparts.dev/go-unifi/unifi"
)

func lookupClient(t *testing.T, collections ...*wireCollection) *Client {
	t.Helper()
	controller := newWireController(t, collections...)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: controller.url, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	return &Client{ApiClient: api, Site: "default"}
}

// lookupRead reads a data source configured with only the given strings, and
// returns its state and the diagnostics' text.
func lookupRead(
	t *testing.T,
	newDataSource func() datasource.DataSource,
	client *Client,
	keys map[string]string,
) (tfsdk.State, string) {
	t.Helper()
	ctx := context.Background()
	d := newDataSource()
	var configured datasource.ConfigureResponse
	checkedAs[datasource.DataSourceWithConfigure](t, d).Configure(ctx,
		datasource.ConfigureRequest{ProviderData: client}, &configured)
	var schema datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &schema)

	typ, ok := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatal("the schema is not an object")
	}
	values := map[string]tftypes.Value{}
	for name, attributeType := range typ.AttributeTypes {
		var value any
		if key, ok := keys[name]; ok {
			value = key
		}
		values[name] = tftypes.NewValue(attributeType, value)
	}
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema}}
	d.Read(ctx, datasource.ReadRequest{
		Config: tfsdk.Config{Schema: schema.Schema, Raw: tftypes.NewValue(typ, values)},
	}, &response)
	var messages []string
	for _, diagnostic := range response.Diagnostics {
		messages = append(messages, diagnostic.Summary()+": "+diagnostic.Detail())
	}
	return response.State, strings.Join(messages, "\n")
}

func TestLookupDataSources(t *testing.T) {
	const secret = "do-not-report-this"
	devices := &wireCollection{path: "/api/s/default/stat/device", v1: true, docs: []map[string]any{
		{"_id": "dev-1", "mac": "00:11:22:33:44:55", "name": "office", "model": "USL8LP", "type": "usw", "ip": "10.0.0.2", "x_baresip_password": secret},
		{"_id": "dev-2", "mac": "00:11:22:33:44:66", "name": "office"},
	}}
	wlans := &wireCollection{path: "/api/s/default/rest/wlanconf", v1: true, docs: []map[string]any{
		{"_id": "wlan-1", "name": "home", "security": "wpapsk", "x_passphrase": secret, "enabled": true},
		{"_id": "wlan-2", "name": "guest"},
		{"_id": "wlan-3", "name": "guest"},
	}}
	apGroups := &wireCollection{path: "/v2/api/site/default/apgroups"}
	groups := &wireCollection{path: "/api/s/default/rest/firewallgroup", v1: true, docs: []map[string]any{
		{"_id": "grp-1", "name": "web", "group_type": "port-group", "group_members": []any{"80", "443"}},
		{"_id": "grp-2", "name": "twice", "group_type": "port-group"},
		{"_id": "grp-3", "name": "twice", "group_type": "address-group"},
	}}
	networks := &wireCollection{path: "/api/s/default/rest/networkconf", v1: true, docs: []map[string]any{
		{"_id": "net-lan", "name": "Primary", "purpose": "corporate"},
		{
			"_id": "net-wan", "name": "Primary", "purpose": "wan", "wan_networkgroup": "WAN",
			"wan_type": "pppoe", "x_wan_password": secret, "wan_vlan_enabled": true, "wan_vlan": 35,
		},
		{"_id": "net-wan2", "name": "Backup", "purpose": "wan", "wan_networkgroup": "WAN2", "wan_type": "dhcp"},
		{"_id": "net-office", "name": "Office", "purpose": "corporate"},
		{
			"_id": "net-vpn", "name": "Office", "purpose": "remote-user-vpn", "vpn_type": "wireguard-server",
			"ip_subnet": "10.9.0.1/24", "local_port": 51820, "enabled": true,
			"x_wireguard_private_key": "IGcNrPYQBdHs8HBFHwVmH1YAjQ1yqGz9OMN9vHuH3VY=",
			"wireguard_public_key":    "cHVibGljLWtleS1wdWJsaWMta2V5LXB1YmxpYy1rZXk=",
		},
		{"_id": "net-vpn2", "name": "Twin", "purpose": "remote-user-vpn", "vpn_type": "l2tp-server", "x_ipsec_pre_shared_key": secret},
		{"_id": "net-vpn3", "name": "Twin", "purpose": "remote-user-vpn", "vpn_type": "openvpn-server", "x_server_key": secret},
	}}
	client := lookupClient(t, devices, wlans, apGroups, groups, networks)

	for _, tc := range []struct {
		name   string
		source func() datasource.DataSource
		keys   map[string]string
		// id is the object found, or empty when the read must fail with errors.
		id     string
		want   []string
		errors []string
	}{
		{name: "device by mac", source: NewDeviceDataSource, keys: map[string]string{"mac": "00-11-22-33-44-55"}, id: "dev-1", want: []string{"10.0.0.2", "USL8LP"}},
		{name: "device by id", source: NewDeviceDataSource, keys: map[string]string{"id": "dev-2"}, id: "dev-2"},
		{name: "device name twice", source: NewDeviceDataSource, keys: map[string]string{"name": "office"}, errors: []string{"dev-1, dev-2"}},
		{name: "device by name and mac", source: NewDeviceDataSource, keys: map[string]string{"name": "office", "mac": "00:11:22:33:44:66"}, id: "dev-2"},
		{name: "device with no key", source: NewDeviceDataSource, errors: []string{"`id`, `mac`, `name`"}},
		{name: "wlan by name", source: NewWLANDataSource, keys: map[string]string{"name": "home"}, id: "wlan-1", want: []string{"wpapsk"}},
		{name: "wlan by id", source: NewWLANDataSource, keys: map[string]string{"id": "wlan-2"}, id: "wlan-2"},
		{name: "wlan name twice", source: NewWLANDataSource, keys: map[string]string{"name": "guest"}, errors: []string{"wlan-2, wlan-3"}},
		{name: "wlan missing", source: NewWLANDataSource, keys: map[string]string{"name": "nope"}, errors: []string{"WLAN Not Found", `name "nope"`}},
		{name: "firewall group by name", source: NewFirewallGroupDataSource, keys: map[string]string{"name": "web"}, id: "grp-1", want: []string{"port-group", "443"}},
		{name: "firewall group name twice", source: NewFirewallGroupDataSource, keys: map[string]string{"name": "twice"}, errors: []string{"grp-2, grp-3"}},
		{name: "wan by name skips the LAN", source: NewWANDataSource, keys: map[string]string{"name": "Primary"}, id: "net-wan", want: []string{"pppoe", "35"}},
		{name: "wan by network group", source: NewWANDataSource, keys: map[string]string{"networkgroup": "WAN2"}, id: "net-wan2", want: []string{"Backup"}},
		{name: "wan by a LAN's id", source: NewWANDataSource, keys: map[string]string{"id": "net-lan"}, errors: []string{"Not Found"}},
		{name: "vpn server by name skips the LAN", source: NewVPNServerDataSource, keys: map[string]string{"name": "Office"}, id: "net-vpn", want: []string{"51820", "cHVibGljLWtleS"}},
		{name: "vpn server name twice", source: NewVPNServerDataSource, keys: map[string]string{"name": "Twin"}, errors: []string{"net-vpn2, net-vpn3"}},
		{name: "l2tp server", source: NewVPNServerDataSource, keys: map[string]string{"id": "net-vpn2"}, id: "net-vpn2"},
		{name: "openvpn server", source: NewVPNServerDataSource, keys: map[string]string{"id": "net-vpn3"}, id: "net-vpn3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, messages := lookupRead(t, tc.source, client, tc.keys)
			if tc.id == "" {
				for _, want := range tc.errors {
					if !strings.Contains(messages, want) {
						t.Errorf("error %q does not contain %q", messages, want)
					}
				}
				return
			}
			if messages != "" {
				t.Fatal(messages)
			}
			got := state.Raw.String()
			for _, want := range append(tc.want, tc.id) {
				if !strings.Contains(got, want) {
					t.Errorf("state has no %q: %s", want, got)
				}
			}
			for _, leak := range []string{secret, "IGcNrPYQBdHs"} {
				if strings.Contains(got, leak) {
					t.Errorf("state reports a secret: %s", got)
				}
			}
		})
	}
}

// testAccLookup applies config and checks that each data source found the
// object the resource of the same type and name made.
func testAccLookup(t *testing.T, config string, matching map[string][]string) {
	var checks []resource.TestCheckFunc
	for address, attributes := range matching {
		managed := strings.SplitN(strings.TrimPrefix(address, "data."), ".", 2)
		for _, attribute := range append(attributes, "id") {
			checks = append(checks, resource.TestCheckResourceAttrPair(
				address, attribute, managed[0]+".test", attribute))
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: config,
			Check:  resource.ComposeTestCheckFunc(checks...),
		}},
	})
}

func TestAccFirewallGroupDataSource_basic(t *testing.T) {
	testAccLookup(t, testAccFirewallGroupFrameworkConfig_basic()+`
data "unifi_firewall_group" "by_name" {
  name = unifi_firewall_group.test.name
}

data "unifi_firewall_group" "by_id" {
  id = unifi_firewall_group.test.id
}
`, map[string][]string{
		"data.unifi_firewall_group.by_name": {"type", "members.#"},
		"data.unifi_firewall_group.by_id":   {"name"},
	})
}

func TestAccWLANDataSource_basic(t *testing.T) {
	config := strings.Replace(testAccWLANFrameworkConfig_basic(), `"wlan1"`, `"tfacc-wlan-lookup"`, 1)
	testAccLookup(t, config+`
data "unifi_wlan" "by_name" {
  name = unifi_wlan.test.name
}
`, map[string][]string{"data.unifi_wlan.by_name": {"security", "network_id", "user_group_id"}})
}

func TestAccWANDataSource_basic(t *testing.T) {
	testAccLookup(t, `
resource "unifi_wan" "test" {
  name    = "test-wan-lookup"
  type    = "dhcp"
  enabled = true
}

data "unifi_wan" "by_name" {
  name = unifi_wan.test.name
}
`, map[string][]string{"data.unifi_wan.by_name": {"type", "networkgroup"}})
}

func TestAccVPNServerDataSource_basic(t *testing.T) {
	testAccLookup(t, `
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-lookup"
  subnet = "10.103.0.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
  }
}

data "unifi_vpn_server" "by_name" {
  name = unifi_vpn_server.test.name
}
`, map[string][]string{"data.unifi_vpn_server.by_name": {"subnet", "wireguard.public_key", "wireguard.port"}})
}

func TestAccDeviceDataSource_byMAC(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device data source acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "unifi_device" "test" {
  mac = %q
}
`, mac),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.unifi_device.test", "id"),
				resource.TestCheckResourceAttrSet("data.unifi_device.test", "model"),
			),
		}},
	})
}
