package models

import (
	"context"
	"maps"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// AttributeTypes returns the attribute types for the client info object.
func AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":                           types.StringType,
		"mac":                          types.StringType,
		"name":                         types.StringType,
		"display_name":                 types.StringType,
		"hostname":                     types.StringType,
		"ip":                           types.StringType,
		"fixed_ip":                     types.StringType,
		"network_id":                   types.StringType,
		"network_name":                 types.StringType,
		"usergroup_id":                 types.StringType,
		"blocked":                      types.BoolType,
		"is_guest":                     types.BoolType,
		"is_wired":                     types.BoolType,
		"authorized":                   types.BoolType,
		"status":                       types.StringType,
		"uptime":                       timetypes.GoDurationType{},
		"first_seen":                   types.Int64Type,
		"last_seen":                    types.Int64Type,
		"oui":                          types.StringType,
		"local_dns_record":             types.StringType,
		"local_dns_record_enabled":     types.BoolType,
		"use_fixedip":                  types.BoolType,
		"ap_mac":                       types.StringType,
		"channel":                      types.Int64Type,
		"radio":                        types.StringType,
		"radio_name":                   types.StringType,
		"essid":                        types.StringType,
		"bssid":                        types.StringType,
		"signal":                       types.Int64Type,
		"rssi":                         types.Int64Type,
		"noise":                        types.Int64Type,
		"tx_rate":                      types.Int64Type,
		"rx_rate":                      types.Int64Type,
		"tx_bytes":                     types.Int64Type,
		"rx_bytes":                     types.Int64Type,
		"wired_rate_mbps":              types.Int64Type,
		"sw_port":                      types.Int64Type,
		"last_uplink_mac":              types.StringType,
		"last_uplink_name":             types.StringType,
		"last_uplink_remote_port":      types.Int64Type,
		"last_connection_network_id":   types.StringType,
		"last_connection_network_name": types.StringType,

		// go-unifi v1.117's attributes, typed from the generated schema.
		"dot1x_identity":                 V117Type("dot1x_identity"),
		"ai_icon":                        V117Type("ai_icon"),
		"assigned_user":                  V117Type("assigned_user"),
		"average_rssi":                   V117Type("average_rssi"),
		"device_supervisor":              V117Type("device_supervisor"),
		"device_type_id":                 V117Type("device_type_id"),
		"eagerly_discovered":             V117Type("eagerly_discovered"),
		"external_client_id":             V117Type("external_client_id"),
		"fixed_ap_mac":                   V117Type("fixed_ap_mac"),
		"graceful_shutdown_triggered_at": V117Type("graceful_shutdown_triggered_at"),
		"last_rssi":                      V117Type("last_rssi"),
		"last_uplink_remote_unit_id":     V117Type("last_uplink_remote_unit_id"),
		"matter":                         V117Type("matter"),
		"mld_mac":                        V117Type("mld_mac"),
		"mlo_details":                    V117Type("mlo_details"),
		"note":                           V117Type("note"),
		"peer_id":                        V117Type("peer_id"),
		"remote_ip":                      V117Type("remote_ip"),
		"roam_count":                     V117Type("roam_count"),
		"sw_port_unit_id":                V117Type("sw_port_unit_id"),
		"token_id":                       V117Type("token_id"),
		"uplink_confident":               V117Type("uplink_confident"),
		"uplink_id":                      V117Type("uplink_id"),
		"uplink_name":                    V117Type("uplink_name"),
		"uplink_tbr_mac":                 V117Type("uplink_tbr_mac"),
		"uplink_tbr_name":                V117Type("uplink_tbr_name"),
		"ups_device":                     V117Type("ups_device"),
		"usage_bytes":                    V117Type("usage_bytes"),
		"vlan":                           V117Type("vlan"),
		"vpn_interface":                  V117Type("vpn_interface"),
		"vpn_type":                       V117Type("vpn_type"),
	}
}

// ClientInfoAttrValues converts one client. A v1.117 attribute that fails to
// convert is left out, so building the object from these values fails loudly
// rather than serving a partial client.
func ClientInfoAttrValues(
	ctx context.Context,
	clientInfo *unifi.ClientInfo,
) map[string]attr.Value {
	values := clientInfoBaseValues(clientInfo)
	if v117, diags := ClientInfoV117Values(ctx, clientInfo); !diags.HasError() {
		maps.Copy(values, v117)
	}
	return values
}

func clientInfoBaseValues(
	clientInfo *unifi.ClientInfo,
) map[string]attr.Value {
	return map[string]attr.Value{
		"id":                         util.StringValueOrNull(&clientInfo.Id),
		"mac":                        util.StringValueOrNull(clientInfo.Mac),
		"name":                       util.StringValueOrNull(clientInfo.Name),
		"display_name":               util.StringValueOrNull(clientInfo.DisplayName),
		"hostname":                   util.StringValueOrNull(clientInfo.Hostname),
		"ip":                         util.StringValueOrNull(clientInfo.IP),
		"fixed_ip":                   util.StringValueOrNull(clientInfo.FixedIP),
		"network_id":                 util.StringValueOrNull(clientInfo.NetworkId),
		"network_name":               util.StringValueOrNull(clientInfo.NetworkName),
		"usergroup_id":               util.StringValueOrNull(clientInfo.UsergroupId),
		"blocked":                    types.BoolValue(util.OrZero(clientInfo.Blocked)),
		"is_guest":                   types.BoolValue(util.OrZero(clientInfo.IsGuest)),
		"is_wired":                   types.BoolValue(util.OrZero(clientInfo.IsWired)),
		"authorized":                 types.BoolValue(util.OrZero(clientInfo.Authorized)),
		"status":                     util.StringValueOrNull(clientInfo.Status),
		"uptime":                     util.DurationPtrValue(clientInfo.Uptime, time.Second),
		"first_seen":                 types.Int64PointerValue(clientInfo.FirstSeen),
		"last_seen":                  types.Int64PointerValue(clientInfo.LastSeen),
		"oui":                        util.StringValueOrNull(clientInfo.Oui),
		"local_dns_record":           util.StringValueOrNull(clientInfo.LocalDNSRecord),
		"local_dns_record_enabled":   types.BoolValue(util.OrZero(clientInfo.LocalDNSRecordEnabled)),
		"use_fixedip":                types.BoolValue(util.OrZero(clientInfo.UseFixedip)),
		"ap_mac":                     util.StringValueOrNull(clientInfo.ApMac),
		"channel":                    types.Int64PointerValue(clientInfo.Channel),
		"radio":                      util.StringValueOrNull(clientInfo.Radio),
		"radio_name":                 util.StringValueOrNull(clientInfo.RadioName),
		"essid":                      util.StringValueOrNull(clientInfo.Essid),
		"bssid":                      util.StringValueOrNull(clientInfo.Bssid),
		"signal":                     types.Int64PointerValue(clientInfo.Signal),
		"rssi":                       types.Int64PointerValue(clientInfo.Rssi),
		"noise":                      types.Int64PointerValue(clientInfo.Noise),
		"tx_rate":                    types.Int64PointerValue(clientInfo.TxRate),
		"rx_rate":                    types.Int64PointerValue(clientInfo.RxRate),
		"tx_bytes":                   types.Int64PointerValue(clientInfo.TxBytes),
		"rx_bytes":                   types.Int64PointerValue(clientInfo.RxBytes),
		"wired_rate_mbps":            types.Int64PointerValue(clientInfo.WiredRateMbps),
		"sw_port":                    types.Int64PointerValue(clientInfo.SwPort),
		"last_uplink_mac":            util.StringValueOrNull(clientInfo.LastUplinkMac),
		"last_uplink_name":           util.StringValueOrNull(clientInfo.LastUplinkName),
		"last_uplink_remote_port":    types.Int64PointerValue(clientInfo.LastUplinkRemotePort),
		"last_connection_network_id": util.StringValueOrNull(clientInfo.LastConnectionNetworkId),
		"last_connection_network_name": util.StringValueOrNull(
			clientInfo.LastConnectionNetworkName,
		),
	}
}
