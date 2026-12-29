package models

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_client_info"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// The client attributes go-unifi v1.117 added. Every one is read-only: the
// three client data sources serve them as computed, typed from the generated
// unifi_client_info schema so the shapes cannot drift from what is served.
// The models use plain Go types; the framework maps a nil pointer or slice to
// null, so a member the controller left out reads as null.

// ClientInfoV117Model carries the v1.117 attributes of one client.
type ClientInfoV117Model struct {
	Dot1xIdentity               *string               `tfsdk:"dot1x_identity"`
	AiIcon                      *clientAiIconModel    `tfsdk:"ai_icon"`
	AssignedUser                *clientAssignedUser   `tfsdk:"assigned_user"`
	AverageRssi                 *int64                `tfsdk:"average_rssi"`
	DeviceSupervisor            *clientSupervisor     `tfsdk:"device_supervisor"`
	DeviceTypeID                *int64                `tfsdk:"device_type_id"`
	EagerlyDiscovered           *bool                 `tfsdk:"eagerly_discovered"`
	ExternalClientID            *string               `tfsdk:"external_client_id"`
	FixedApMAC                  *string               `tfsdk:"fixed_ap_mac"`
	GracefulShutdownTriggeredAt *int64                `tfsdk:"graceful_shutdown_triggered_at"`
	LastRssi                    *int64                `tfsdk:"last_rssi"`
	LastUplinkRemoteUnitID      *int64                `tfsdk:"last_uplink_remote_unit_id"`
	Matter                      *clientMatterModel    `tfsdk:"matter"`
	MldMAC                      *string               `tfsdk:"mld_mac"`
	MloDetails                  []clientMloDetail     `tfsdk:"mlo_details"`
	Note                        *string               `tfsdk:"note"`
	PeerID                      *string               `tfsdk:"peer_id"`
	RemoteIP                    *string               `tfsdk:"remote_ip"`
	RoamCount                   *int64                `tfsdk:"roam_count"`
	SwPortUnitID                *int64                `tfsdk:"sw_port_unit_id"`
	TokenID                     *string               `tfsdk:"token_id"`
	UplinkConfident             *bool                 `tfsdk:"uplink_confident"`
	UplinkID                    *string               `tfsdk:"uplink_id"`
	UplinkName                  *string               `tfsdk:"uplink_name"`
	UplinkTbrMAC                *string               `tfsdk:"uplink_tbr_mac"`
	UplinkTbrName               *string               `tfsdk:"uplink_tbr_name"`
	UpsDevice                   *clientUpsDeviceModel `tfsdk:"ups_device"`
	UsageBytes                  *float64              `tfsdk:"usage_bytes"`
	VLAN                        *int64                `tfsdk:"vlan"`
	VPNInterface                *string               `tfsdk:"vpn_interface"`
	VPNType                     *string               `tfsdk:"vpn_type"`
}

type clientAiIconModel struct {
	Assets       []clientAiIconAsset `tfsdk:"assets"`
	IconID       *string             `tfsdk:"icon_id"`
	Manufacturer *string             `tfsdk:"manufacturer"`
	Model        *string             `tfsdk:"model"`
}

type clientAiIconAsset struct {
	Height *int64  `tfsdk:"height"`
	URL    *string `tfsdk:"url"`
	Width  *int64  `tfsdk:"width"`
}

type clientAssignedUser struct {
	AvatarURL *string `tfsdk:"avatar_url"`
	Name      *string `tfsdk:"name"`
}

type clientSupervisor struct {
	ConsecutiveFailures        *int64              `tfsdk:"consecutive_failures"`
	ControlMode                *string             `tfsdk:"control_mode"`
	LastActionTimestamp        *int64              `tfsdk:"last_action_timestamp"`
	LastCheckTimestamp         *int64              `tfsdk:"last_check_timestamp"`
	NextAllowedActionTimestamp *int64              `tfsdk:"next_allowed_action_timestamp"`
	PowerSources               []clientPowerSource `tfsdk:"power_sources"`
}

type clientPowerSource struct {
	ClientPsuIndex   *int64  `tfsdk:"client_psu_index"`
	PowerSourceIndex *int64  `tfsdk:"power_source_index"`
	PowerSourceMAC   *string `tfsdk:"power_source_mac"`
	PowerSourceType  *string `tfsdk:"power_source_type"`
}

type clientMatterModel struct {
	BasicInfo  *clientMatterBasicInfo `tfsdk:"basic_info"`
	Connection *string                `tfsdk:"connection"`
	DeviceName *string                `tfsdk:"device_name"`
	Endpoints  []clientMatterEndpoint `tfsdk:"endpoints"`
	Fabrics    []clientMatterFabric   `tfsdk:"fabrics"`
	NodeID     *int64                 `tfsdk:"node_id"`
	Status     *string                `tfsdk:"status"`
}

type clientMatterBasicInfo struct {
	HardwareVersion       *int64  `tfsdk:"hardware_version"`
	HardwareVersionString *string `tfsdk:"hardware_version_string"`
	NodeLabel             *string `tfsdk:"node_label"`
	ProductID             *int64  `tfsdk:"product_id"`
	ProductName           *string `tfsdk:"product_name"`
	SerialNumber          *string `tfsdk:"serial_number"`
	SoftwareVersion       *int64  `tfsdk:"software_version"`
	SoftwareVersionString *string `tfsdk:"software_version_string"`
	UniqueID              *string `tfsdk:"unique_id"`
	VendorID              *int64  `tfsdk:"vendor_id"`
	VendorName            *string `tfsdk:"vendor_name"`
}

type clientMatterEndpoint struct {
	Battery        *clientMatterBattery `tfsdk:"battery"`
	Clusters       []string             `tfsdk:"clusters"`
	DeviceTypeName *string              `tfsdk:"device_type_name"`
	EndpointID     *int64               `tfsdk:"endpoint_id"`
}

type clientMatterBattery struct {
	ChargeLevel      *string `tfsdk:"charge_level"`
	PercentRemaining *int64  `tfsdk:"percent_remaining"`
}

type clientMatterFabric struct {
	Label      *string `tfsdk:"label"`
	VendorID   *int64  `tfsdk:"vendor_id"`
	VendorName *string `tfsdk:"vendor_name"`
}

type clientMloDetail struct {
	Channel       *int64  `tfsdk:"channel"`
	ChannelWidth  *string `tfsdk:"channel_width"`
	MAC           *string `tfsdk:"mac"`
	Mimo          *string `tfsdk:"mimo"`
	Noise         *int64  `tfsdk:"noise"`
	Radio         *string `tfsdk:"radio"`
	RadioName     *string `tfsdk:"radio_name"`
	RadioProto    *string `tfsdk:"radio_proto"`
	RateImbalance *int64  `tfsdk:"rate_imbalance"`
	Rssi          *int64  `tfsdk:"rssi"`
	RxBytes       *int64  `tfsdk:"rx_bytes"`
	RxBytesR      *int64  `tfsdk:"rx_bytes_r"`
	RxPackets     *int64  `tfsdk:"rx_packets"`
	RxRate        *int64  `tfsdk:"rx_rate"`
	Signal        *int64  `tfsdk:"signal"`
	TxBytes       *int64  `tfsdk:"tx_bytes"`
	TxBytesR      *int64  `tfsdk:"tx_bytes_r"`
	TxMcsIndex    *int64  `tfsdk:"tx_mcs_index"`
	TxPackets     *int64  `tfsdk:"tx_packets"`
	TxRate        *int64  `tfsdk:"tx_rate"`
}

type clientUpsDeviceModel struct {
	MAC  *string `tfsdk:"mac"`
	Name *string `tfsdk:"name"`
}

// nonEmpty reads an omitempty string the way the rest of the client data
// sources do: an empty string is absent.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// NewClientInfoV117Model converts the v1.117 members of a client.
func NewClientInfoV117Model(ci *unifi.ClientInfo) ClientInfoV117Model {
	m := ClientInfoV117Model{
		Dot1xIdentity:               nonEmpty(util.OrZero(ci.Dot1XIdentity)),
		AverageRssi:                 ci.AverageRssi,
		DeviceTypeID:                ci.DeviceTypeID,
		EagerlyDiscovered:           new(util.OrZero(ci.EagerlyDiscovered)),
		ExternalClientID:            nonEmpty(util.OrZero(ci.ExternalClientID)),
		FixedApMAC:                  nonEmpty(util.OrZero(ci.FixedApMAC)),
		GracefulShutdownTriggeredAt: ci.GracefulShutdownTriggeredAt,
		LastRssi:                    ci.LastRssi,
		LastUplinkRemoteUnitID:      ci.LastUplinkRemoteUnitID,
		MldMAC:                      nonEmpty(util.OrZero(ci.MldMAC)),
		Note:                        nonEmpty(util.OrZero(ci.Note)),
		PeerID:                      nonEmpty(util.OrZero(ci.PeerID)),
		RemoteIP:                    nonEmpty(util.OrZero(ci.RemoteIP)),
		RoamCount:                   ci.RoamCount,
		SwPortUnitID:                ci.SwPortUnitID,
		TokenID:                     nonEmpty(util.OrZero(ci.TokenID)),
		UplinkConfident:             new(util.OrZero(ci.UplinkConfident)),
		UplinkID:                    nonEmpty(util.OrZero(ci.UplinkID)),
		UplinkName:                  nonEmpty(util.OrZero(ci.UplinkName)),
		UplinkTbrMAC:                nonEmpty(util.OrZero(ci.UplinkTbrMAC)),
		UplinkTbrName:               nonEmpty(util.OrZero(ci.UplinkTbrName)),
		UsageBytes:                  new(util.OrZero(ci.UsageBytes)),
		VLAN:                        ci.VLAN,
		VPNInterface:                nonEmpty(util.OrZero(ci.VPNInterface)),
		VPNType:                     nonEmpty(util.OrZero(ci.VPNType)),
	}
	if icon := ci.AiIcon; icon != nil {
		m.AiIcon = &clientAiIconModel{
			IconID: nonEmpty(util.OrZero(icon.IconID)), Manufacturer: nonEmpty(util.OrZero(icon.Manufacturer)), Model: nonEmpty(util.OrZero(icon.Model)),
		}
		for _, asset := range icon.Assets {
			m.AiIcon.Assets = append(m.AiIcon.Assets, clientAiIconAsset{
				Height: asset.Height, URL: nonEmpty(util.OrZero(asset.Url)), Width: asset.Width,
			})
		}
	}
	if user := ci.AssignedUser; user != nil {
		m.AssignedUser = &clientAssignedUser{AvatarURL: nonEmpty(util.OrZero(user.AvatarUrl)), Name: nonEmpty(util.OrZero(user.Name))}
	}
	if s := ci.DeviceSupervisor; s != nil {
		m.DeviceSupervisor = &clientSupervisor{
			ConsecutiveFailures:        s.ConsecutiveFailures,
			ControlMode:                nonEmpty(util.OrZero(s.ControlMode)),
			LastActionTimestamp:        s.LastActionTimestamp,
			LastCheckTimestamp:         s.LastCheckTimestamp,
			NextAllowedActionTimestamp: s.NextAllowedActionTimestamp,
		}
		for _, source := range s.PowerSources {
			m.DeviceSupervisor.PowerSources = append(m.DeviceSupervisor.PowerSources, clientPowerSource{
				ClientPsuIndex:   source.ClientPsuIndex,
				PowerSourceIndex: source.PowerSourceIndex,
				PowerSourceMAC:   nonEmpty(util.OrZero(source.PowerSourceMAC)),
				PowerSourceType:  nonEmpty(util.OrZero(source.PowerSourceType)),
			})
		}
	}
	if matter := ci.Matter; matter != nil {
		m.Matter = newClientMatterModel(matter)
	}
	for _, link := range ci.MloDetails {
		m.MloDetails = append(m.MloDetails, clientMloDetail{
			Channel: link.Channel, ChannelWidth: nonEmpty(util.OrZero(link.ChannelWidth)), MAC: nonEmpty(util.OrZero(link.MAC)),
			Mimo: nonEmpty(util.OrZero(link.Mimo)), Noise: link.Noise, Radio: nonEmpty(util.OrZero(link.Radio)),
			RadioName: nonEmpty(util.OrZero(link.RadioName)), RadioProto: nonEmpty(util.OrZero(link.RadioProto)),
			RateImbalance: link.RateImbalance, Rssi: link.Rssi, RxBytes: link.RxBytes, RxBytesR: link.RxBytesR,
			RxPackets: link.RxPackets, RxRate: link.RxRate, Signal: link.Signal, TxBytes: link.TxBytes,
			TxBytesR: link.TxBytesR, TxMcsIndex: link.TxMcsIndex, TxPackets: link.TxPackets, TxRate: link.TxRate,
		})
	}
	if ups := ci.UpsDevice; ups != nil {
		m.UpsDevice = &clientUpsDeviceModel{MAC: nonEmpty(util.OrZero(ups.MAC)), Name: nonEmpty(util.OrZero(ups.Name))}
	}
	return m
}

func newClientMatterModel(matter *unifi.ClientInfoMatter) *clientMatterModel {
	m := &clientMatterModel{
		Connection: nonEmpty(util.OrZero(matter.Connection)),
		DeviceName: nonEmpty(util.OrZero(matter.DeviceName)),
		NodeID:     matter.NodeID,
		Status:     nonEmpty(util.OrZero(matter.Status)),
	}
	if info := matter.BasicInfo; info != nil {
		m.BasicInfo = &clientMatterBasicInfo{
			HardwareVersion:       info.HardwareVersion,
			HardwareVersionString: nonEmpty(util.OrZero(info.HardwareVersionString)),
			NodeLabel:             nonEmpty(util.OrZero(info.NodeLabel)),
			ProductID:             info.ProductID,
			ProductName:           nonEmpty(util.OrZero(info.ProductName)),
			SerialNumber:          nonEmpty(util.OrZero(info.SerialNumber)),
			SoftwareVersion:       info.SoftwareVersion,
			SoftwareVersionString: nonEmpty(util.OrZero(info.SoftwareVersionString)),
			UniqueID:              nonEmpty(util.OrZero(info.UniqueID)),
			VendorID:              info.VendorID,
			VendorName:            nonEmpty(util.OrZero(info.VendorName)),
		}
	}
	for _, endpoint := range matter.Endpoints {
		e := clientMatterEndpoint{
			Clusters:       endpoint.Clusters,
			DeviceTypeName: nonEmpty(util.OrZero(endpoint.DeviceTypeName)),
			EndpointID:     endpoint.EndpointID,
		}
		if battery := endpoint.Battery; battery != nil {
			e.Battery = &clientMatterBattery{
				ChargeLevel: nonEmpty(util.OrZero(battery.ChargeLevel)), PercentRemaining: battery.PercentRemaining,
			}
		}
		m.Endpoints = append(m.Endpoints, e)
	}
	for _, fabric := range matter.Fabrics {
		m.Fabrics = append(m.Fabrics, clientMatterFabric{
			Label: nonEmpty(util.OrZero(fabric.Label)), VendorID: fabric.VendorID, VendorName: nonEmpty(util.OrZero(fabric.VendorName)),
		})
	}
	return m
}

// V117Type types one v1.117 attribute from the generated unifi_client_info
// schema, which client_info_list and client_list serve with the same shape.
func V117Type(name string) attr.Type {
	return datasource_client_info.ClientInfoDsDataSourceSchema(context.Background()).Attributes[name].GetType()
}

// ClientInfoV117AttributeTypes types every v1.117 attribute.
func ClientInfoV117AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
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

// ClientInfoV117Values converts the v1.117 members of a client to attribute
// values, keyed as ClientInfoV117AttributeTypes is.
func ClientInfoV117Values(ctx context.Context, ci *unifi.ClientInfo) (map[string]attr.Value, diag.Diagnostics) {
	object, diags := types.ObjectValueFrom(ctx, ClientInfoV117AttributeTypes(), NewClientInfoV117Model(ci))
	if diags.HasError() {
		return nil, diags
	}
	return object.Attributes(), diags
}
