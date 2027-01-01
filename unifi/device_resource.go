package unifi

import (
	"context"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_device "oddparts.dev/terraform-provider-unifi/internal/generated/resource_device"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

// portOverrideModel describes the port override data model.
type portOverrideModel struct {
	Index                         types.Int64          `tfsdk:"index"`
	Name                          types.String         `tfsdk:"name"`
	PortProfileID                 types.String         `tfsdk:"port_profile_id"`
	OpMode                        types.String         `tfsdk:"op_mode"`
	PoeMode                       types.String         `tfsdk:"poe_mode"`
	AggregateMembers              types.List           `tfsdk:"aggregate_members"`
	Autoneg                       types.Bool           `tfsdk:"autoneg"`
	Dot1xCtrl                     types.String         `tfsdk:"dot1x_ctrl"`
	Dot1XIDleTimeout              timetypes.GoDuration `tfsdk:"dot1x_idle_timeout"`
	EgressRateLimitKbps           types.Int64          `tfsdk:"egress_rate_limit_kbps"`
	EgressRateLimitKbpsEnabled    types.Bool           `tfsdk:"egress_rate_limit_kbps_enabled"`
	ExcludedNetworkIDs            types.Set            `tfsdk:"excluded_networkconf_ids"`
	FecMode                       types.String         `tfsdk:"fec_mode"`
	FlowControlEnabled            types.Bool           `tfsdk:"flow_control_enabled"`
	Forward                       types.String         `tfsdk:"forward"`
	FullDuplex                    types.Bool           `tfsdk:"full_duplex"`
	Isolation                     types.Bool           `tfsdk:"isolation"`
	LldpmedEnabled                types.Bool           `tfsdk:"lldpmed_enabled"`
	LldpmedNotifyEnabled          types.Bool           `tfsdk:"lldpmed_notify_enabled"`
	MirrorPortIDX                 types.Int64          `tfsdk:"mirror_port_idx"`
	MulticastRouterNetworkconfIDs types.Set            `tfsdk:"multicast_router_networkconf_ids"`
	NativeNetworkID               types.String         `tfsdk:"native_networkconf_id"`
	PortKeepaliveEnabled          types.Bool           `tfsdk:"port_keepalive_enabled"`
	PortSecurityEnabled           types.Bool           `tfsdk:"port_security_enabled"`
	PortSecurityMACAddress        types.List           `tfsdk:"port_security_mac_address"`
	PriorityQueue1Level           types.Int64          `tfsdk:"priority_queue1_level"`
	PriorityQueue2Level           types.Int64          `tfsdk:"priority_queue2_level"`
	PriorityQueue3Level           types.Int64          `tfsdk:"priority_queue3_level"`
	PriorityQueue4Level           types.Int64          `tfsdk:"priority_queue4_level"`
	SettingPreference             types.String         `tfsdk:"setting_preference"`
	Speed                         types.Int64          `tfsdk:"speed"`
	StormctrlBroadcastEnabled     types.Bool           `tfsdk:"stormctrl_bcast_enabled"`
	StormctrlBroadcastLevel       types.Int64          `tfsdk:"stormctrl_bcast_level"`
	StormctrlBroadcastRate        types.Int64          `tfsdk:"stormctrl_bcast_rate"`
	StormctrlMcastEnabled         types.Bool           `tfsdk:"stormctrl_mcast_enabled"`
	StormctrlMcastLevel           types.Int64          `tfsdk:"stormctrl_mcast_level"`
	StormctrlMcastRate            types.Int64          `tfsdk:"stormctrl_mcast_rate"`
	StormctrlType                 types.String         `tfsdk:"stormctrl_type"`
	StormctrlUcastEnabled         types.Bool           `tfsdk:"stormctrl_ucast_enabled"`
	StormctrlUcastLevel           types.Int64          `tfsdk:"stormctrl_ucast_level"`
	StormctrlUcastRate            types.Int64          `tfsdk:"stormctrl_ucast_rate"`
	StpPortMode                   types.Bool           `tfsdk:"stp_port_mode"`
	TaggedNetworkIDs              types.Set            `tfsdk:"tagged_networkconf_ids"`
	TaggedVLANMgmt                types.String         `tfsdk:"tagged_vlan_mgmt"`
	VoiceNetworkID                types.String         `tfsdk:"voice_networkconf_id"`
}

func (m portOverrideModel) AttributeTypes() map[string]attr.Type {
	return portOverrideAttrTypes()
}

// configNetworkModel describes the config network data model.
type configNetworkModel struct {
	Type           types.String `tfsdk:"type"`
	IP             types.String `tfsdk:"ip"`
	Netmask        types.String `tfsdk:"netmask"`
	Gateway        types.String `tfsdk:"gateway"`
	DNS1           types.String `tfsdk:"dns1"`
	DNS2           types.String `tfsdk:"dns2"`
	DNSsuffix      types.String `tfsdk:"dnssuffix"`
	BondingEnabled types.Bool   `tfsdk:"bonding_enabled"`
}

// radioTableModel describes the radio table data model.
type radioTableModel struct {
	Radio                 types.String `tfsdk:"radio"`
	Channel               types.String `tfsdk:"channel"`
	Ht                    types.Int64  `tfsdk:"ht"`
	TxPower               types.String `tfsdk:"tx_power"`
	TxPowerMode           types.String `tfsdk:"tx_power_mode"`
	MinRssiEnabled        types.Bool   `tfsdk:"min_rssi_enabled"`
	MinRssi               types.Int64  `tfsdk:"min_rssi"`
	AntennaGain           types.Int64  `tfsdk:"antenna_gain"`
	AntennaID             types.Int64  `tfsdk:"antenna_id"`
	Dfs                   types.Bool   `tfsdk:"dfs"`
	HardNoiseFloorEnabled types.Bool   `tfsdk:"hard_noise_floor_enabled"`
	LoadbalanceEnabled    types.Bool   `tfsdk:"loadbalance_enabled"`
	Maxsta                types.Int64  `tfsdk:"maxsta"`
	Name                  types.String `tfsdk:"name"`
	SensLevel             types.Int64  `tfsdk:"sens_level"`
	SensLevelEnabled      types.Bool   `tfsdk:"sens_level_enabled"`
	VwireEnabled          types.Bool   `tfsdk:"vwire_enabled"`
}

// outletOverrideModel describes the outlet override data model.
type outletOverrideModel struct {
	Index        types.Int64  `tfsdk:"index"`
	Name         types.String `tfsdk:"name"`
	RelayState   types.Bool   `tfsdk:"relay_state"`
	CycleEnabled types.Bool   `tfsdk:"cycle_enabled"`
}

// dropAssistedRoaming removes radio_table attributes UniFi Network 10.x dropped;
// prior state still carries them, and the framework rejects a schema mismatch on decode.
func dropAssistedRoaming(state map[string]any) {
	radios, ok := state["radio_table"].([]any)
	if !ok {
		return
	}
	for _, r := range radios {
		if rm, ok := r.(map[string]any); ok {
			delete(rm, "assisted_roaming_enabled")
			delete(rm, "assisted_roaming_rssi")
		}
	}
}

// cleanMAC normalizes MAC address format.
func cleanMAC(mac string) string {
	mac = strings.ReplaceAll(mac, "-", ":")
	mac = strings.ToLower(mac)
	return mac
}

var deviceSchemaOnce = sync.OnceValue(func() rschema.Schema {
	return resource_device.DeviceResourceSchema(context.Background())
})

func portOverrideAttrTypes() map[string]attr.Type {
	return resourcekit.NestedAttrTypes(deviceSchemaOnce(), "port_override")
}

func configNetworkAttrTypes() map[string]attr.Type {
	return resourcekit.NestedAttrTypes(deviceSchemaOnce(), "config_network")
}

func radioTableAttrTypes() map[string]attr.Type {
	return resourcekit.NestedAttrTypes(deviceSchemaOnce(), "radio_table")
}

func outletOverrideAttrTypes() map[string]attr.Type {
	return resourcekit.NestedAttrTypes(deviceSchemaOnce(), "outlet_overrides")
}
