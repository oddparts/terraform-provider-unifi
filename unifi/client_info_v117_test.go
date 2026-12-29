package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/models"
	gounifi "oddparts.dev/go-unifi/unifi"
)

// populatedClientInfo sets every v1.117 member, nested ones included, so a
// conversion that drops one reads it as null.
func populatedClientInfo() *gounifi.ClientInfo {
	n := func(v int64) *int64 { return &v }
	return &gounifi.ClientInfo{
		Mac: new("00:11:22:33:44:55"), Dot1XIdentity: new("alice"), AverageRssi: n(-50), DeviceTypeID: n(3),
		EagerlyDiscovered: new(true), ExternalClientID: new("ext"), FixedApMAC: new("00:11:22:33:44:66"),
		GracefulShutdownTriggeredAt: n(1), LastRssi: n(-55), LastUplinkRemoteUnitID: n(2),
		MldMAC: new("00:11:22:33:44:77"), Note: new("note"), PeerID: new("peer"), RemoteIP: new("192.0.2.1"),
		RoamCount: n(4), SwPortUnitID: n(5), TokenID: new("token"), UplinkConfident: new(true),
		UplinkID: new("uplink"), UplinkName: new("switch"), UplinkTbrMAC: new("00:11:22:33:44:88"),
		UplinkTbrName: new("tbr"), UsageBytes: new(float64(1.5)), VLAN: n(10), VPNInterface: new("wg0"), VPNType: new("wireguard"),
		AiIcon: &gounifi.ClientInfoAiIcon{
			IconID: new("icon"), Manufacturer: new("maker"), Model: new("model"),
			Assets: []gounifi.ClientInfoAssets{{Height: n(1), Url: new("https://example.com"), Width: n(2)}},
		},
		AssignedUser: &gounifi.ClientInfoAssignedUser{AvatarUrl: new("https://example.com/a"), Name: new("alice")},
		DeviceSupervisor: &gounifi.ClientInfoDeviceSupervisor{
			ConsecutiveFailures: n(0), ControlMode: new("auto"), LastActionTimestamp: n(1),
			LastCheckTimestamp: n(2), NextAllowedActionTimestamp: n(3),
			PowerSources: []gounifi.ClientInfoPowerSources{{
				ClientPsuIndex: n(0), PowerSourceIndex: n(1), PowerSourceMAC: new("00:11:22:33:44:99"), PowerSourceType: new("poe"),
			}},
		},
		Matter: &gounifi.ClientInfoMatter{
			Connection: new("thread"), DeviceName: new("lamp"), NodeID: n(9), Status: new("online"),
			BasicInfo: &gounifi.ClientInfoBasicInfo{
				HardwareVersion: n(1), HardwareVersionString: new("1"), NodeLabel: new("lamp"), ProductID: n(2),
				ProductName: new("Lamp"), SerialNumber: new("sn"), SoftwareVersion: n(3), SoftwareVersionString: new("3"),
				UniqueID: new("uid"), VendorID: n(4), VendorName: new("vendor"),
			},
			Endpoints: []gounifi.ClientInfoEndpoints{{
				Battery:  &gounifi.ClientInfoBattery{ChargeLevel: new("ok"), PercentRemaining: n(90)},
				Clusters: []string{"onoff"}, DeviceTypeName: new("light"), EndpointID: n(1),
			}},
			Fabrics: []gounifi.ClientInfoFabrics{{Label: new("home"), VendorID: n(5), VendorName: new("vendor")}},
		},
		MloDetails: []gounifi.ClientInfoMloDetails{{
			Channel: n(36), ChannelWidth: new("80"), MAC: new("00:11:22:33:44:aa"), Mimo: new("2x2"), Noise: n(-90),
			Radio: new("na"), RadioName: new("wifi1"), RadioProto: new("be"), RateImbalance: n(0), Rssi: n(-40),
			RxBytes: n(1), RxBytesR: n(2), RxPackets: n(3), RxRate: n(4), Signal: n(-41),
			TxBytes: n(5), TxBytesR: n(6), TxMcsIndex: n(7), TxPackets: n(8), TxRate: n(9),
		}},
		UpsDevice: &gounifi.ClientInfoUpsDevice{MAC: new("00:11:22:33:44:bb"), Name: new("ups")},
	}
}

// requireNoNull fails on any null value at any depth under name.
func requireNoNull(t *testing.T, name string, value any) {
	t.Helper()
	switch v := value.(type) {
	case basetypes.ObjectValue:
		if v.IsNull() {
			t.Errorf("%s is null", name)
			return
		}
		for member, inner := range v.Attributes() {
			requireNoNull(t, name+"."+member, inner)
		}
	case basetypes.ListValue:
		if v.IsNull() || len(v.Elements()) == 0 {
			t.Errorf("%s is null or empty", name)
			return
		}
		for _, inner := range v.Elements() {
			requireNoNull(t, name+"[]", inner)
		}
	case interface{ IsNull() bool }:
		if v.IsNull() {
			t.Errorf("%s is null", name)
		}
	}
}

// Every v1.117 attribute, at every depth, reads through from a populated
// client: none is dropped on the way to state.
func TestClientInfoV117ValuesCarryEveryMember(t *testing.T) {
	values, diags := models.ClientInfoV117Values(context.Background(), populatedClientInfo())
	if diags.HasError() {
		t.Fatalf("convert: %v", diags)
	}
	if len(values) != len(models.ClientInfoV117AttributeTypes()) {
		t.Fatalf("converted %d attributes, want %d", len(values), len(models.ClientInfoV117AttributeTypes()))
	}
	for name, value := range values {
		requireNoNull(t, name, value)
	}
}

// The unifi_client_info data source stores the v1.117 attributes through its
// own served schema.
func TestClientInfoDataSourceStoresV117Attributes(t *testing.T) {
	ctx := context.Background()
	resp := &datasource.SchemaResponse{}
	NewClientInfoDataSource().Schema(ctx, datasource.SchemaRequest{}, resp)
	state := tfsdk.State{Schema: resp.Schema}
	data := clientInfoDataSourceModel{
		Uptime:              timetypes.NewGoDurationNull(),
		Timeouts:            timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{"read": types.StringType})},
		ClientInfoV117Model: models.NewClientInfoV117Model(populatedClientInfo()),
	}
	if diags := state.Set(ctx, &data); diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}
	var matter types.Object
	if diags := state.GetAttribute(ctx, path.Root("matter"), &matter); diags.HasError() {
		t.Fatalf("read matter back: %v", diags)
	}
	requireNoNull(t, "matter", matter)
}

// Both list data sources build each client element with the v1.117
// attributes, populated or, for client_list without enrichment, null.
func TestClientListsBuildElementsWithV117Attributes(t *testing.T) {
	ctx := context.Background()
	info := populatedClientInfo()
	if _, diags := types.ObjectValue(models.AttributeTypes(), models.ClientInfoAttrValues(ctx, info)); diags.HasError() {
		t.Errorf("client_info_list element: %v", diags)
	}
	client := &gounifi.Client{ID: "id", MAC: info.Mac}
	for name, enrichment := range map[string]*gounifi.ClientInfo{"enriched": info, "bare": nil} {
		object, diags := types.ObjectValue(clientListEntryAttrTypes(), clientListEntryValues(client, enrichment))
		if diags.HasError() {
			t.Errorf("client_list %s element: %v", name, diags)
			continue
		}
		if enrichment != nil {
			requireNoNull(t, name+".matter", object.Attributes()["matter"])
		}
	}
}
