package unifi

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_client_info"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/models"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

var _ datasource.DataSource = &clientInfoDataSource{}

func NewClientInfoDataSource() datasource.DataSource {
	return &clientInfoDataSource{}
}

type clientInfoDataSource struct {
	dataSourceWithClient
}

type clientInfoDataSourceModel struct {
	ID                        types.String         `tfsdk:"id"`
	Site                      types.String         `tfsdk:"site"`
	MAC                       types.String         `tfsdk:"mac"`
	Name                      types.String         `tfsdk:"name"`
	DisplayName               types.String         `tfsdk:"display_name"`
	Hostname                  types.String         `tfsdk:"hostname"`
	IP                        types.String         `tfsdk:"ip"`
	FixedIP                   types.String         `tfsdk:"fixed_ip"`
	NetworkID                 types.String         `tfsdk:"network_id"`
	NetworkName               types.String         `tfsdk:"network_name"`
	UsergroupID               types.String         `tfsdk:"usergroup_id"`
	Blocked                   types.Bool           `tfsdk:"blocked"`
	IsGuest                   types.Bool           `tfsdk:"is_guest"`
	IsWired                   types.Bool           `tfsdk:"is_wired"`
	Authorized                types.Bool           `tfsdk:"authorized"`
	Status                    types.String         `tfsdk:"status"`
	Uptime                    timetypes.GoDuration `tfsdk:"uptime"`
	FirstSeen                 types.Int64          `tfsdk:"first_seen"`
	LastSeen                  types.Int64          `tfsdk:"last_seen"`
	Oui                       types.String         `tfsdk:"oui"`
	LocalDNSRecord            types.String         `tfsdk:"local_dns_record"`
	LocalDNSRecordEnabled     types.Bool           `tfsdk:"local_dns_record_enabled"`
	UseFixedIP                types.Bool           `tfsdk:"use_fixedip"`
	APMAC                     types.String         `tfsdk:"ap_mac"`
	Channel                   types.Int64          `tfsdk:"channel"`
	Radio                     types.String         `tfsdk:"radio"`
	RadioName                 types.String         `tfsdk:"radio_name"`
	Essid                     types.String         `tfsdk:"essid"`
	BSSID                     types.String         `tfsdk:"bssid"`
	Signal                    types.Int64          `tfsdk:"signal"`
	RSSI                      types.Int64          `tfsdk:"rssi"`
	Noise                     types.Int64          `tfsdk:"noise"`
	TxRate                    types.Int64          `tfsdk:"tx_rate"`
	RxRate                    types.Int64          `tfsdk:"rx_rate"`
	TxBytes                   types.Int64          `tfsdk:"tx_bytes"`
	RxBytes                   types.Int64          `tfsdk:"rx_bytes"`
	WiredRateMbps             types.Int64          `tfsdk:"wired_rate_mbps"`
	SwPort                    types.Int64          `tfsdk:"sw_port"`
	LastUplinkMAC             types.String         `tfsdk:"last_uplink_mac"`
	LastUplinkName            types.String         `tfsdk:"last_uplink_name"`
	LastUplinkRemotePort      types.Int64          `tfsdk:"last_uplink_remote_port"`
	LastConnectionNetworkID   types.String         `tfsdk:"last_connection_network_id"`
	LastConnectionNetworkName types.String         `tfsdk:"last_connection_network_name"`
	Timeouts                  timeouts.Value       `tfsdk:"timeouts"`

	// go-unifi v1.117's attributes, shared with the list data sources.
	models.ClientInfoV117Model
}

func (d *clientInfoDataSource) Metadata(
	ctx context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_client_info"
}

func (d *clientInfoDataSource) Schema(
	ctx context.Context,
	req datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	resp.Schema = datasource_client_info.ClientInfoDsDataSourceSchema(ctx)
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(ctx)
}

func (d *clientInfoDataSource) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	var data clientInfoDataSourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	readTimeout, timeoutDiags := data.Timeouts.Read(ctx, 20*time.Minute)
	resp.Diagnostics.Append(timeoutDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	site := data.Site.ValueString()
	if site == "" {
		site = d.client.Site
	}

	mac := data.MAC.ValueString()
	if mac == "" {
		resp.Diagnostics.AddError(
			"Missing MAC Address",
			"MAC address is required to retrieve client information.",
		)
		return
	}

	clientInfo, err := d.client.GetClientInfo(ctx, site, mac)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Client Info",
			fmt.Sprintf("Could not read client info for MAC %s: %s", mac, resourcekit.DiagErrorText(err)),
		)
		return
	}

	data.ID = util.StringValueOrNull(&clientInfo.Id)
	data.Name = util.StringValueOrNull(clientInfo.Name)
	data.DisplayName = util.StringValueOrNull(clientInfo.DisplayName)
	data.Hostname = util.StringValueOrNull(clientInfo.Hostname)
	data.IP = util.StringValueOrNull(clientInfo.IP)
	data.FixedIP = util.StringValueOrNull(clientInfo.FixedIP)
	data.NetworkID = util.StringValueOrNull(clientInfo.NetworkId)
	data.NetworkName = util.StringValueOrNull(clientInfo.NetworkName)
	data.UsergroupID = util.StringValueOrNull(clientInfo.UsergroupId)
	data.Blocked = types.BoolValue(util.OrZero(clientInfo.Blocked))
	data.IsGuest = types.BoolValue(util.OrZero(clientInfo.IsGuest))
	data.IsWired = types.BoolValue(util.OrZero(clientInfo.IsWired))
	data.Authorized = types.BoolValue(util.OrZero(clientInfo.Authorized))
	data.Status = util.StringValueOrNull(clientInfo.Status)
	data.Uptime = util.DurationPtrValue(clientInfo.Uptime, time.Second)
	data.FirstSeen = types.Int64PointerValue(clientInfo.FirstSeen)
	data.LastSeen = types.Int64PointerValue(clientInfo.LastSeen)
	data.Oui = util.StringValueOrNull(clientInfo.Oui)
	data.LocalDNSRecord = util.StringValueOrNull(clientInfo.LocalDNSRecord)
	data.LocalDNSRecordEnabled = types.BoolValue(util.OrZero(clientInfo.LocalDNSRecordEnabled))
	data.UseFixedIP = types.BoolValue(util.OrZero(clientInfo.UseFixedip))
	data.APMAC = util.StringValueOrNull(clientInfo.ApMac)
	data.Channel = types.Int64PointerValue(clientInfo.Channel)
	data.Radio = util.StringValueOrNull(clientInfo.Radio)
	data.RadioName = util.StringValueOrNull(clientInfo.RadioName)
	data.Essid = util.StringValueOrNull(clientInfo.Essid)
	data.BSSID = util.StringValueOrNull(clientInfo.Bssid)
	data.Signal = types.Int64PointerValue(clientInfo.Signal)
	data.RSSI = types.Int64PointerValue(clientInfo.Rssi)
	data.Noise = types.Int64PointerValue(clientInfo.Noise)
	data.TxRate = types.Int64PointerValue(clientInfo.TxRate)
	data.RxRate = types.Int64PointerValue(clientInfo.RxRate)
	data.TxBytes = types.Int64PointerValue(clientInfo.TxBytes)
	data.RxBytes = types.Int64PointerValue(clientInfo.RxBytes)
	data.WiredRateMbps = types.Int64PointerValue(clientInfo.WiredRateMbps)
	data.SwPort = types.Int64PointerValue(clientInfo.SwPort)
	data.LastUplinkMAC = util.StringValueOrNull(clientInfo.LastUplinkMac)
	data.LastUplinkName = util.StringValueOrNull(clientInfo.LastUplinkName)
	data.LastConnectionNetworkID = util.StringValueOrNull(clientInfo.LastConnectionNetworkId)
	data.LastConnectionNetworkName = util.StringValueOrNull(clientInfo.LastConnectionNetworkName)
	data.LastUplinkRemotePort = types.Int64PointerValue(clientInfo.LastUplinkRemotePort)
	data.Site = util.StringValueOrNull(&site)
	data.ClientInfoV117Model = models.NewClientInfoV117Model(clientInfo)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
