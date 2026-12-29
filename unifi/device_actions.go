package unifi

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/action/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/action_device_locate"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/action_device_restart"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/action_device_upgrade"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/action_port_power_cycle"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// commandAction sends one device command and returns once the controller has
// accepted it. Each embedder names itself in its own Metadata, which
// cmd/metadata-contract-gen reads.
type commandAction[M any] struct {
	client *Client
	verb   string
	schema func(context.Context) schema.Schema
	limit  func(*M) timeouts.Value
	// send calls the SDK exactly once: a command must never go out twice.
	send func(context.Context, *Client, *M) error
}

func (a *commandAction[M]) Schema(
	ctx context.Context,
	_ action.SchemaRequest,
	resp *action.SchemaResponse,
) {
	resp.Schema = a.schema(ctx)
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(ctx)
}

func (a *commandAction[M]) Configure(
	_ context.Context,
	req action.ConfigureRequest,
	resp *action.ConfigureResponse,
) {
	if client, ok := actionClient(req.ProviderData, &resp.Diagnostics); ok {
		a.client = client
	}
}

func (a *commandAction[M]) Invoke(
	ctx context.Context,
	req action.InvokeRequest,
	resp *action.InvokeResponse,
) {
	var config M
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit := a.limit(&config)
	invokeTimeout, diags := limit.Invoke(ctx, 20*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, invokeTimeout)
	defer cancel()

	if err := a.send(ctx, a.client, &config); err != nil {
		resp.Diagnostics.AddError("Error Sending Device Command",
			fmt.Sprintf("Could not %s: %s", a.verb, resourcekit.DiagErrorText(err)))
	}
}

type deviceRestartAction struct {
	commandAction[deviceRestartActionModel]
}

type deviceRestartActionModel struct {
	DeviceMAC hwtypes.MACAddress `tfsdk:"device_mac"`
	Timeouts  timeouts.Value     `tfsdk:"timeouts"`
}

func (a *deviceRestartAction) Metadata(
	_ context.Context,
	req action.MetadataRequest,
	resp *action.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_device_restart"
}

func NewDeviceRestartAction() action.Action {
	return &deviceRestartAction{commandAction[deviceRestartActionModel]{
		verb:   "restart the device",
		schema: action_device_restart.DeviceRestartActionSchema,
		limit:  func(m *deviceRestartActionModel) timeouts.Value { return m.Timeouts },
		send: func(ctx context.Context, c *Client, m *deviceRestartActionModel) error {
			return c.RestartDevice(ctx, c.Site, m.DeviceMAC.ValueString())
		},
	}}
}

type deviceLocateAction struct {
	commandAction[deviceLocateActionModel]
}

type deviceLocateActionModel struct {
	DeviceMAC hwtypes.MACAddress `tfsdk:"device_mac"`
	Enabled   types.Bool         `tfsdk:"enabled"`
	Timeouts  timeouts.Value     `tfsdk:"timeouts"`
}

func (a *deviceLocateAction) Metadata(
	_ context.Context,
	req action.MetadataRequest,
	resp *action.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_device_locate"
}

func NewDeviceLocateAction() action.Action {
	return &deviceLocateAction{commandAction[deviceLocateActionModel]{
		verb:   "set the device's locate LED",
		schema: action_device_locate.DeviceLocateActionSchema,
		limit:  func(m *deviceLocateActionModel) timeouts.Value { return m.Timeouts },
		send: func(ctx context.Context, c *Client, m *deviceLocateActionModel) error {
			if m.Enabled.ValueBool() {
				return c.LocateDevice(ctx, c.Site, m.DeviceMAC.ValueString())
			}
			return c.StopLocatingDevice(ctx, c.Site, m.DeviceMAC.ValueString())
		},
	}}
}

type deviceUpgradeAction struct {
	commandAction[deviceUpgradeActionModel]
}

type deviceUpgradeActionModel struct {
	DeviceMAC hwtypes.MACAddress `tfsdk:"device_mac"`
	URL       types.String       `tfsdk:"url"`
	Timeouts  timeouts.Value     `tfsdk:"timeouts"`
}

func (a *deviceUpgradeAction) Metadata(
	_ context.Context,
	req action.MetadataRequest,
	resp *action.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_device_upgrade"
}

func NewDeviceUpgradeAction() action.Action {
	return &deviceUpgradeAction{commandAction[deviceUpgradeActionModel]{
		verb:   "upgrade the device",
		schema: action_device_upgrade.DeviceUpgradeActionSchema,
		limit:  func(m *deviceUpgradeActionModel) timeouts.Value { return m.Timeouts },
		send: func(ctx context.Context, c *Client, m *deviceUpgradeActionModel) error {
			if m.URL.IsNull() {
				return c.UpgradeDevice(ctx, c.Site, m.DeviceMAC.ValueString())
			}
			return c.UpgradeDeviceExternal(ctx, c.Site, m.DeviceMAC.ValueString(), m.URL.ValueString())
		},
	}}
}

type portPowerCycleAction struct {
	commandAction[portPowerCycleActionModel]
}

type portPowerCycleActionModel struct {
	DeviceMAC  hwtypes.MACAddress `tfsdk:"device_mac"`
	PortNumber types.Int64        `tfsdk:"port_number"`
	Timeouts   timeouts.Value     `tfsdk:"timeouts"`
}

func (a *portPowerCycleAction) Metadata(
	_ context.Context,
	req action.MetadataRequest,
	resp *action.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_port_power_cycle"
}

func NewPortPowerCycleAction() action.Action {
	return &portPowerCycleAction{commandAction[portPowerCycleActionModel]{
		verb:   "power-cycle the port",
		schema: action_port_power_cycle.PortPowerCycleActionSchema,
		limit:  func(m *portPowerCycleActionModel) timeouts.Value { return m.Timeouts },
		send: func(ctx context.Context, c *Client, m *portPowerCycleActionModel) error {
			port := m.PortNumber.ValueInt64()
			if port < 1 {
				return fmt.Errorf("port_number counts from 1, got %d", port)
			}
			return c.PowerCyclePort(ctx, c.Site, m.DeviceMAC.ValueString(), int(port))
		},
	}}
}
