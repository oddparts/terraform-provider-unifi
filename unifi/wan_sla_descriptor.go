package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_wan_sla "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wan_sla"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

func wanSlaKitSpec() resourcekit.Spec[wanSlaKitModel, ui.WANSLA] {
	return resourcekit.Spec[wanSlaKitModel, ui.WANSLA]{
		TypeName: "wan_sla",
		Subject:  "WAN SLA Profile",
		IDWire:   "_id",
		New:      func() *ui.WANSLA { return &ui.WANSLA{} },
		ID:       func(m *wanSlaKitModel) *types.String { return &m.ID },
		Site:     func(m *wanSlaKitModel) *types.String { return &m.Site },
		Timeouts: func(m *wanSlaKitModel) *timeouts.Value { return &m.Timeouts },
		// The controller refuses two monitors with one type and target.
		ElementKeys: map[string][]string{"monitors": {"type", "target"}},
		Fields: resourcekit.Override(wanSlaGenFields(), []resourcekit.Field[wanSlaKitModel, ui.WANSLA]{
			resourcekit.PatchedSlice(resourcekit.ObjectListField[wanSlaKitModel, ui.WANSLA, ui.WANSLAMonitors]{
				Wire:      "monitors",
				Model:     func(m *wanSlaKitModel) *types.List { return &m.Monitors },
				SDK:       func(s *ui.WANSLA) *[]ui.WANSLAMonitors { return &s.Monitors },
				AttrTypes: wanSlaMonitorsAttrTypes,
				Encode:    wanSlaMonitorToAPI,
				Decode:    wanSlaMonitorFromAPI,
				Elide:     resourcekit.KeepZero,
			}, func(p *ui.WANSLAPatch) *ui.OptSlice[ui.WANSLAMonitors] { return &p.Monitors }),
		}),
		Patch: wanSlaPatchBackend(nil),
		Backend: resourcekit.Backend[ui.WANSLA]{
			GetID: func(s *ui.WANSLA) string { return s.ID },
		},
	}
}

func wanSlaMonitorToAPI(ctx context.Context, object types.Object) (ui.WANSLAMonitors, diag.Diagnostics) {
	var m wanSlaMonitorsModel
	diags := object.As(ctx, &m, basetypes.ObjectAsOptions{})
	var alert wanSlaMonitorsAlertModel
	diags.Append(m.Alert.As(ctx, &alert, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return ui.WANSLAMonitors{}, diags
	}
	out := ui.WANSLAMonitors{
		Type: m.Type.ValueStringPointer(), Target: m.Target.ValueStringPointer(), Domain: m.Domain.ValueStringPointer(),
		Interval: m.Interval.ValueInt64Pointer(), TimePeriod: m.TimePeriod.ValueInt64Pointer(),
		Alert: &ui.WANSLAAlert{
			ThresholdPolicy:  alert.ThresholdPolicy.ValueStringPointer(),
			LatencyThreshold: alert.LatencyThreshold.ValueInt64Pointer(),
			JitterThreshold:  alert.JitterThreshold.ValueInt64Pointer(),
			LossThreshold:    alert.LossThreshold.ValueInt64Pointer(),
		},
	}
	// Unknown for a monitor the controller has not numbered yet.
	if !m.MonitorID.IsUnknown() {
		out.MonitorID = m.MonitorID.ValueInt64Pointer()
	}
	return out, diags
}

func wanSlaMonitorFromAPI(ctx context.Context, sdk ui.WANSLAMonitors) (types.Object, diag.Diagnostics) {
	alert := types.ObjectNull(wanSlaMonitorsAlertAttrTypes)
	var diags diag.Diagnostics
	if sdk.Alert != nil {
		alert, diags = types.ObjectValueFrom(ctx, wanSlaMonitorsAlertAttrTypes, wanSlaMonitorsAlertModel{
			ThresholdPolicy:  util.StringValueOrNull(sdk.Alert.ThresholdPolicy),
			LatencyThreshold: types.Int64PointerValue(sdk.Alert.LatencyThreshold),
			JitterThreshold:  types.Int64PointerValue(sdk.Alert.JitterThreshold),
			LossThreshold:    types.Int64PointerValue(sdk.Alert.LossThreshold),
		})
	}
	object, d := types.ObjectValueFrom(ctx, wanSlaMonitorsAttrTypes, wanSlaMonitorsModel{
		Type: util.StringValueOrNull(sdk.Type), Target: util.StringValueOrNull(sdk.Target),
		Domain:   util.StringValueOrNull(sdk.Domain),
		Interval: types.Int64PointerValue(sdk.Interval), TimePeriod: types.Int64PointerValue(sdk.TimePeriod),
		MonitorID: types.Int64PointerValue(sdk.MonitorID), Alert: alert,
	})
	diags.Append(d...)
	return object, diags
}

func wanSlaKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_wan_sla.WanSlaResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

func wanSlaKitList() resourcekit.ListSpec[ui.WANSLA] {
	return resourcekit.ListSpec[ui.WANSLA]{
		ConfigSchema: resourcekit.ListSchema("WAN SLA profiles", []string{"name", "monitor_health_type"}),
		DisplayName: func(s *ui.WANSLA) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.WANSLA) string{
			"name":                func(s *ui.WANSLA) string { return util.OrZero(s.Name) },
			"monitor_health_type": func(s *ui.WANSLA) string { return util.OrZero(s.MonitorHealthType) },
		},
	}
}

func wanSlaKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.WANSLA] {
	return resourcekit.Backend[ui.WANSLA]{
		Read:   client.GetWANSLA,
		Delete: client.DeleteWANSLA,
		List:   client.ListWANSLA,
		GetID:  func(s *ui.WANSLA) string { return s.ID },
	}
}

func wanSlaPatchBackend(client *ui.ApiClient) resourcekit.Patcher[wanSlaKitModel, ui.WANSLA] {
	return resourcekit.PatchBackend[wanSlaKitModel, ui.WANSLA, ui.WANSLAPatch]{
		Create: resourcekit.CreateFrom[wanSlaKitModel, ui.WANSLA, ui.WANSLAPatch](client.CreateWANSLA),
		Patch: keepingV2(client, "wan-slas", client.PatchWANSLA, client.GetWANSLA, keepRules{
			"monitors": {by: "type target"},
		}),
	}
}
