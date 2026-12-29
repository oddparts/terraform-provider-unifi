package unifi

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	resource_firewall_policy "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_policy"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// firewallPolicyScheduleAlways is the schedule a new policy gets.
const firewallPolicyScheduleAlways = "ALWAYS"

// app_ids/app_category_ids (go-unifi v1.105.0's application-based firewall
// matching) are deliberately unmodeled here: matching_target's validator
// still rejects APP/APP_CATEGORY, since there's no catalog attribute to
// populate them from.

// firewallPolicyEndpointValues is the union of FirewallPolicySource and
// FirewallPolicyDestination, converted separately since Go can't reach a
// struct field generically. MatchMAC, ClientMACs and go-unifi v1.117's MAC,
// user and group members exist only on a source; WebDomains, WebGroupID and
// WebMatchingType only on a destination.
type firewallPolicyEndpointValues struct {
	ZoneID                string
	MatchingTarget        string
	MatchingTargetType    string
	Port                  string
	PortGroupID           string
	IPGroupID             string
	PortMatchingType      string
	MatchMAC              bool
	MatchOppositeIPs      bool
	MatchOppositeNetworks bool
	MatchOppositePorts    bool
	NetworkIDs            []string
	ClientMACs            []string
	IPs                   []string
	WebDomains            []string
	MAC                   string
	MACs                  []string
	MACGroupID            string
	Regions               []string
	RADIUSUserIDs         []string
	UlpUserIDs            []string
	UlpUserGroupIDs       []string
	WireguardUserIDs      []string
	Iid                   string
	MatchOppositeIid      bool
	WebGroupID            string
	WebMatchingType       string
}

// firewallPolicySourceAttrTypes and firewallPolicyDestinationAttrTypes type
// each side's object: the endpoint union minus what go-unifi v1.117 removed
// from that side's struct because the controller doesn't store it there --
// web_domains on a source, client_macs and match_mac on a destination.
func firewallPolicySourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"zone_id":                 types.StringType,
		"matching_target":         types.StringType,
		"network_ids":             types.ListType{ElemType: types.StringType},
		"client_macs":             types.ListType{ElemType: types.StringType},
		"ips":                     types.ListType{ElemType: types.StringType},
		"port":                    types.StringType,
		"port_group_id":           types.StringType,
		"ip_group_id":             types.StringType,
		"port_matching_type":      types.StringType,
		"matching_target_type":    types.StringType,
		"match_mac":               types.BoolType,
		"match_opposite_ips":      types.BoolType,
		"match_opposite_networks": types.BoolType,
		"match_opposite_ports":    types.BoolType,
		"mac":                     types.StringType,
		"macs":                    types.ListType{ElemType: types.StringType},
		"mac_group_id":            types.StringType,
		"regions":                 types.ListType{ElemType: types.StringType},
		"radius_user_ids":         types.ListType{ElemType: types.StringType},
		"ulp_user_ids":            types.ListType{ElemType: types.StringType},
		"ulp_user_group_ids":      types.ListType{ElemType: types.StringType},
		"wireguard_user_ids":      types.ListType{ElemType: types.StringType},
		"iid":                     types.StringType,
		"match_opposite_iid":      types.BoolType,
	}
}

func firewallPolicyDestinationAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"zone_id":                 types.StringType,
		"matching_target":         types.StringType,
		"network_ids":             types.ListType{ElemType: types.StringType},
		"ips":                     types.ListType{ElemType: types.StringType},
		"web_domains":             types.ListType{ElemType: types.StringType},
		"port":                    types.StringType,
		"port_group_id":           types.StringType,
		"ip_group_id":             types.StringType,
		"port_matching_type":      types.StringType,
		"matching_target_type":    types.StringType,
		"match_opposite_ips":      types.BoolType,
		"match_opposite_networks": types.BoolType,
		"match_opposite_ports":    types.BoolType,
		"regions":                 types.ListType{ElemType: types.StringType},
		"web_group_id":            types.StringType,
		"web_matching_type":       types.StringType,
		"iid":                     types.StringType,
		"match_opposite_iid":      types.BoolType,
	}
}

// firewallPolicyEndpointUnion widens one side's object to the union model by
// filling the attributes that side lacks with nulls.
func firewallPolicyEndpointUnion(
	ctx context.Context,
	object types.Object,
) (firewallPolicyEndpointModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	var m firewallPolicyEndpointModel
	unionTypes := m.AttributeTypes()
	attrs := make(map[string]attr.Value, len(unionTypes))
	for name, attrType := range unionTypes {
		if value, ok := object.Attributes()[name]; ok {
			attrs[name] = value
			continue
		}
		null, err := attrType.ValueFromTerraform(ctx, tftypes.NewValue(attrType.TerraformType(ctx), nil))
		if err != nil {
			diags.AddError("Failed to build a null endpoint attribute", resourcekit.DiagErrorText(err))
			return m, diags
		}
		attrs[name] = null
	}
	union, d := types.ObjectValue(unionTypes, attrs)
	diags.Append(d...)
	if diags.HasError() {
		return m, diags
	}
	diags.Append(union.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	return m, diags
}

// firewallPolicyEndpointValuesFrom reads an endpoint object and derives
// matching_target_type on the way out: it's Computed-only, and the controller
// rejects a specific match with an empty type, or a group reference sent as
// SPECIFIC.
func firewallPolicyEndpointValuesFrom(
	ctx context.Context,
	object types.Object,
) (firewallPolicyEndpointValues, diag.Diagnostics) {
	m, diags := firewallPolicyEndpointUnion(ctx, object)
	if diags.HasError() {
		return firewallPolicyEndpointValues{}, diags
	}

	group := m.IPGroupID.ValueString()
	if m.MatchingTarget.ValueString() == "WEB" {
		group = m.WebGroupID.ValueString()
	}
	values := firewallPolicyEndpointValues{
		ZoneID:         m.ZoneID.ValueString(),
		MatchingTarget: m.MatchingTarget.ValueString(),
		MatchingTargetType: firewallPolicyMatchingTargetType(
			m.MatchingTarget.ValueString(),
			m.MatchingTargetType.ValueString(),
			group,
		),
		Port:                  m.Port.ValueString(),
		PortGroupID:           m.PortGroupID.ValueString(),
		IPGroupID:             m.IPGroupID.ValueString(),
		PortMatchingType:      m.PortMatchingType.ValueString(),
		MatchMAC:              m.MatchMAC.ValueBool(),
		MatchOppositeIPs:      m.MatchOppositeIPs.ValueBool(),
		MatchOppositeNetworks: m.MatchOppositeNetworks.ValueBool(),
		MatchOppositePorts:    m.MatchOppositePorts.ValueBool(),
		MAC:                   m.MAC.ValueString(),
		MACGroupID:            m.MACGroupID.ValueString(),
		Iid:                   m.Iid.ValueString(),
		MatchOppositeIid:      m.MatchOppositeIid.ValueBool(),
		WebGroupID:            m.WebGroupID.ValueString(),
		WebMatchingType:       m.WebMatchingType.ValueString(),
	}
	for _, list := range []struct {
		from types.List
		into *[]string
	}{
		{m.NetworkIDs, &values.NetworkIDs},
		{m.ClientMACs, &values.ClientMACs},
		{m.IPs, &values.IPs},
		{m.WebDomains, &values.WebDomains},
		{m.MACs, &values.MACs},
		{m.Regions, &values.Regions},
		{m.RADIUSUserIDs, &values.RADIUSUserIDs},
		{m.UlpUserIDs, &values.UlpUserIDs},
		{m.UlpUserGroupIDs, &values.UlpUserGroupIDs},
		{m.WireguardUserIDs, &values.WireguardUserIDs},
	} {
		if list.from.IsNull() || list.from.IsUnknown() {
			continue
		}
		diags.Append(list.from.ElementsAs(ctx, list.into, false)...)
	}
	return values, diags
}

// firewallPolicyEndpointObjectFrom builds the model's object from what the
// controller returned. The controller's matching_target_type is taken as given:
// it owns the attribute, and preferring a locally derived value here is what
// makes an apply report a change nobody asked for. attrTypes names the side;
// the union's other attributes are dropped.
func firewallPolicyEndpointObjectFrom(
	ctx context.Context,
	values firewallPolicyEndpointValues,
	attrTypes map[string]attr.Type,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := firewallPolicyEndpointModel{
		ZoneID:                types.StringValue(values.ZoneID),
		MatchingTarget:        types.StringValue(values.MatchingTarget),
		MatchingTargetType:    types.StringValue(values.MatchingTargetType),
		Port:                  portToStringValue(values.Port),
		PortGroupID:           types.StringValue(values.PortGroupID),
		IPGroupID:             types.StringValue(values.IPGroupID),
		PortMatchingType:      types.StringValue(values.PortMatchingType),
		MatchMAC:              types.BoolValue(values.MatchMAC),
		MatchOppositeIPs:      types.BoolValue(values.MatchOppositeIPs),
		MatchOppositeNetworks: types.BoolValue(values.MatchOppositeNetworks),
		MatchOppositePorts:    types.BoolValue(values.MatchOppositePorts),
		MAC:                   util.StringValueOrNull(&values.MAC),
		MACGroupID:            util.StringValueOrNull(&values.MACGroupID),
		Iid:                   util.StringValueOrNull(&values.Iid),
		MatchOppositeIid:      types.BoolValue(values.MatchOppositeIid),
		WebGroupID:            util.StringValueOrNull(&values.WebGroupID),
		WebMatchingType:       util.StringValueOrNull(&values.WebMatchingType),
	}
	for _, list := range []struct {
		from []string
		into *types.List
	}{
		{values.NetworkIDs, &m.NetworkIDs},
		{values.ClientMACs, &m.ClientMACs},
		{values.IPs, &m.IPs},
		{values.WebDomains, &m.WebDomains},
	} {
		value, d := types.ListValueFrom(ctx, types.StringType, list.from)
		diags.Append(d...)
		*list.into = value
	}
	// The v1.117 lists carry omitempty on the wire, so an empty one is read
	// as null: absent, not a configured empty list.
	for _, list := range []struct {
		from []string
		into *types.List
	}{
		{values.MACs, &m.MACs},
		{values.Regions, &m.Regions},
		{values.RADIUSUserIDs, &m.RADIUSUserIDs},
		{values.UlpUserIDs, &m.UlpUserIDs},
		{values.UlpUserGroupIDs, &m.UlpUserGroupIDs},
		{values.WireguardUserIDs, &m.WireguardUserIDs},
	} {
		*list.into = types.ListNull(types.StringType)
		if len(list.from) == 0 {
			continue
		}
		value, d := types.ListValueFrom(ctx, types.StringType, list.from)
		diags.Append(d...)
		*list.into = value
	}
	union, d := types.ObjectValueFrom(ctx, m.AttributeTypes(), m)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(attrTypes), diags
	}
	attrs := make(map[string]attr.Value, len(attrTypes))
	for name := range attrTypes {
		attrs[name] = union.Attributes()[name]
	}
	object, d := types.ObjectValue(attrTypes, attrs)
	diags.Append(d...)
	return object, diags
}

// firewallPolicyFillSchedule gives a policy that would hold no schedule the
// always-on one: the controller rejects a write without. An update keeps the
// stored schedule, so it is set only where there is none.
func firewallPolicyFillSchedule(
	ctx context.Context,
	read func(context.Context, string, string) (*ui.FirewallPolicy, error),
	site, id string,
	p *ui.FirewallPolicyPatch,
) {
	if !p.Schedule.IsZero() {
		return
	}
	if id != "" {
		// A failed read is left for the write that follows to report.
		if current, err := read(ctx, site, id); err != nil || current.Schedule != nil {
			return
		}
	}
	p.Schedule = ui.Set(ui.FirewallPolicySchedulePatch{Mode: ui.Set(firewallPolicyScheduleAlways)})
}

func firewallPolicySchedulePatch(v ui.FirewallPolicySchedule) ui.FirewallPolicySchedulePatch {
	var allDay ui.Opt[bool]
	if v.TimeAllDay != nil {
		allDay = ui.Set(*v.TimeAllDay)
	}
	return ui.FirewallPolicySchedulePatch{
		Date: setOrDelete(util.OrZero(v.Date)), DateStart: setOrDelete(util.OrZero(v.DateStart)), DateEnd: setOrDelete(util.OrZero(v.DateEnd)),
		Mode: setOrDelete(util.OrZero(v.Mode)), RepeatOnDays: setOrDeleteSlice(v.RepeatOnDays), TimeAllDay: allDay,
		TimeRangeStart: setOrDelete(util.OrZero(v.TimeRangeStart)), TimeRangeEnd: setOrDelete(util.OrZero(v.TimeRangeEnd)),
	}
}

func firewallPolicySourcePatch(v ui.FirewallPolicySource) ui.FirewallPolicySourcePatch {
	return ui.FirewallPolicySourcePatch{
		ZoneID: ui.Set(util.OrZero(v.ZoneID)), MatchingTarget: setOrDelete(util.OrZero(v.MatchingTarget)),
		MatchingTargetType: setOrDelete(util.OrZero(v.MatchingTargetType)),
		Port:               setOrDelete(util.OrZero(v.Port)), PortGroupID: setOrDelete(util.OrZero(v.PortGroupID)),
		PortMatchingType: setOrDelete(util.OrZero(v.PortMatchingType)),
		IPs:              setOrDeleteSlice(v.IPs), IPGroupID: setOrDelete(util.OrZero(v.IPGroupID)),
		NetworkIDs: setOrDeleteSlice(v.NetworkIDs), ClientMACs: setOrDeleteSlice(v.ClientMACs),
		MatchMAC: ui.Set(util.OrZero(v.MatchMAC)), MatchOppositeIPs: ui.Set(util.OrZero(v.MatchOppositeIPs)),
		MatchOppositeNetworks: ui.Set(util.OrZero(v.MatchOppositeNetworks)), MatchOppositePorts: ui.Set(util.OrZero(v.MatchOppositePorts)),
		MAC: setOrDelete(util.OrZero(v.MAC)), MACs: setOrDeleteSlice(v.MACs), MACGroupID: setOrDelete(util.OrZero(v.MACGroupID)),
		Regions: setOrDeleteSlice(v.Regions), RADIUSUserIDs: setOrDeleteSlice(v.RADIUSUserIDs),
		UlpUserIDs: setOrDeleteSlice(v.UlpUserIDs), UlpUserGroupIDs: setOrDeleteSlice(v.UlpUserGroupIDs),
		WireguardUserIDs: setOrDeleteSlice(v.WireguardUserIDs),
		Iid:              setOrDelete(util.OrZero(v.Iid)), MatchOppositeIid: ui.Set(util.OrZero(v.MatchOppositeIid)),
	}
}

func firewallPolicyDestinationPatch(v ui.FirewallPolicyDestination) ui.FirewallPolicyDestinationPatch {
	return ui.FirewallPolicyDestinationPatch{
		ZoneID: ui.Set(util.OrZero(v.ZoneID)), MatchingTarget: setOrDelete(util.OrZero(v.MatchingTarget)),
		MatchingTargetType: setOrDelete(util.OrZero(v.MatchingTargetType)),
		Port:               setOrDelete(util.OrZero(v.Port)), PortGroupID: setOrDelete(util.OrZero(v.PortGroupID)),
		PortMatchingType: setOrDelete(util.OrZero(v.PortMatchingType)),
		IPs:              setOrDeleteSlice(v.IPs), IPGroupID: setOrDelete(util.OrZero(v.IPGroupID)),
		NetworkIDs: setOrDeleteSlice(v.NetworkIDs), WebDomains: setOrDeleteSlice(v.WebDomains),
		MatchOppositeIPs:      ui.Set(util.OrZero(v.MatchOppositeIPs)),
		MatchOppositeNetworks: ui.Set(util.OrZero(v.MatchOppositeNetworks)), MatchOppositePorts: ui.Set(util.OrZero(v.MatchOppositePorts)),
		Regions: setOrDeleteSlice(v.Regions), WebGroupID: setOrDelete(util.OrZero(v.WebGroupID)),
		WebMatchingType: setOrDelete(util.OrZero(v.WebMatchingType)),
		Iid:             setOrDelete(util.OrZero(v.Iid)), MatchOppositeIid: ui.Set(util.OrZero(v.MatchOppositeIid)),
	}
}

// firewallPolicyScheduleAttrTypes types the schedule block in state.
func firewallPolicyScheduleAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"mode":             types.StringType,
		"date":             types.StringType,
		"date_start":       types.StringType,
		"date_end":         types.StringType,
		"repeat_on_days":   types.ListType{ElemType: types.StringType},
		"time_all_day":     types.BoolType,
		"time_range_start": types.StringType,
		"time_range_end":   types.StringType,
	}
}

type firewallPolicyScheduleModel struct {
	Mode           types.String `tfsdk:"mode"`
	Date           types.String `tfsdk:"date"`
	DateStart      types.String `tfsdk:"date_start"`
	DateEnd        types.String `tfsdk:"date_end"`
	RepeatOnDays   types.List   `tfsdk:"repeat_on_days"`
	TimeAllDay     types.Bool   `tfsdk:"time_all_day"`
	TimeRangeStart types.String `tfsdk:"time_range_start"`
	TimeRangeEnd   types.String `tfsdk:"time_range_end"`
}

func firewallPolicyKitSpec() resourcekit.Spec[firewallPolicyKitModel, ui.FirewallPolicy] {
	return resourcekit.Spec[firewallPolicyKitModel, ui.FirewallPolicy]{
		TypeName: "firewall_policy",
		Subject:  "Firewall Policy",
		New:      func() *ui.FirewallPolicy { return &ui.FirewallPolicy{} },
		ID:       func(m *firewallPolicyKitModel) *types.String { return &m.ID },
		Site:     func(m *firewallPolicyKitModel) *types.String { return &m.Site },
		Timeouts: func(m *firewallPolicyKitModel) *timeouts.Value { return &m.Timeouts },

		Fields: resourcekit.Override(firewallPolicyGenFields(), []resourcekit.Field[firewallPolicyKitModel, ui.FirewallPolicy]{
			// Computed-only: go-unifi publishes no write evidence for it.
			resourcekit.ReadOnly[firewallPolicyKitModel, ui.FirewallPolicy](
				resourcekit.ObjectField[firewallPolicyKitModel, ui.FirewallPolicy, ui.FirewallPolicyCloudTemplate]{
					Wire:      "cloud_template",
					Model:     func(m *firewallPolicyKitModel) *types.Object { return &m.CloudTemplate },
					SDK:       func(s *ui.FirewallPolicy) **ui.FirewallPolicyCloudTemplate { return &s.CloudTemplate },
					AttrTypes: cloudTemplateAttrTypes,
					Encode: func(context.Context, types.Object) (*ui.FirewallPolicyCloudTemplate, diag.Diagnostics) {
						return nil, nil
					},
					Decode: func(_ context.Context, e *ui.FirewallPolicyCloudTemplate) (types.Object, diag.Diagnostics) {
						return cloudTemplateObject(cloudTemplateValues(*e))
					},
					Elide: resourcekit.KeepZero,
				}),
			// Read-only, so it is never sent: index is
			// controller-assigned, and UniFi ignores a client-supplied value.
			resourcekit.ReadOnly[firewallPolicyKitModel, ui.FirewallPolicy](
				resourcekit.Int64PtrField[firewallPolicyKitModel, ui.FirewallPolicy]{
					Wire:  "index",
					Model: func(m *firewallPolicyKitModel) *types.Int64 { return &m.Index },
					SDK:   func(s *ui.FirewallPolicy) **int64 { return &s.Index },
				},
			),
			resourcekit.PatchedAs(resourcekit.ObjectField[
				firewallPolicyKitModel, ui.FirewallPolicy, ui.FirewallPolicySchedule,
			]{
				Wire:      "schedule",
				Model:     func(m *firewallPolicyKitModel) *types.Object { return &m.Schedule },
				SDK:       func(s *ui.FirewallPolicy) **ui.FirewallPolicySchedule { return &s.Schedule },
				AttrTypes: firewallPolicyScheduleAttrTypes(),
				Encode: func(ctx context.Context, object types.Object) (*ui.FirewallPolicySchedule, diag.Diagnostics) {
					var diags diag.Diagnostics
					var m firewallPolicyScheduleModel
					diags.Append(object.As(ctx, &m, basetypes.ObjectAsOptions{})...)
					if diags.HasError() {
						return nil, diags
					}
					out := &ui.FirewallPolicySchedule{
						Mode:           new(m.Mode.ValueString()),
						Date:           new(m.Date.ValueString()),
						DateStart:      new(m.DateStart.ValueString()),
						DateEnd:        new(m.DateEnd.ValueString()),
						TimeRangeStart: new(m.TimeRangeStart.ValueString()),
						TimeRangeEnd:   new(m.TimeRangeEnd.ValueString()),
						TimeAllDay:     m.TimeAllDay.ValueBoolPointer(),
					}
					if !m.RepeatOnDays.IsNull() && !m.RepeatOnDays.IsUnknown() {
						diags.Append(m.RepeatOnDays.ElementsAs(ctx, &out.RepeatOnDays, false)...)
					}
					// An undeclared mode would be refused by the controller as
					// null; default to always-on rather than leave it invalid.
					if util.OrZero(out.Mode) == "" {
						out.Mode = new(firewallPolicyScheduleAlways)
					}
					return out, diags
				},
				Decode: func(ctx context.Context, sdk *ui.FirewallPolicySchedule) (types.Object, diag.Diagnostics) {
					var diags diag.Diagnostics
					days, d := types.ListValueFrom(ctx, types.StringType, sdk.RepeatOnDays)
					diags.Append(d...)
					object, d := types.ObjectValueFrom(ctx, firewallPolicyScheduleAttrTypes(),
						firewallPolicyScheduleModel{
							Mode:           types.StringValue(util.OrZero(sdk.Mode)),
							Date:           types.StringValue(util.OrZero(sdk.Date)),
							DateStart:      types.StringValue(util.OrZero(sdk.DateStart)),
							DateEnd:        types.StringValue(util.OrZero(sdk.DateEnd)),
							RepeatOnDays:   days,
							TimeAllDay:     types.BoolValue(sdk.TimeAllDay != nil && *sdk.TimeAllDay),
							TimeRangeStart: types.StringValue(util.OrZero(sdk.TimeRangeStart)),
							TimeRangeEnd:   types.StringValue(util.OrZero(sdk.TimeRangeEnd)),
						})
					diags.Append(d...)
					return object, diags
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.FirewallPolicyPatch) *ui.Opt[ui.FirewallPolicySchedulePatch] { return &p.Schedule }, firewallPolicySchedulePatch),
			resourcekit.PatchedAs(resourcekit.ObjectField[
				firewallPolicyKitModel, ui.FirewallPolicy, ui.FirewallPolicySource,
			]{
				Wire:      "source",
				Model:     func(m *firewallPolicyKitModel) *types.Object { return &m.Source },
				SDK:       func(s *ui.FirewallPolicy) **ui.FirewallPolicySource { return &s.Source },
				AttrTypes: firewallPolicySourceAttrTypes(),
				Encode: func(ctx context.Context, object types.Object) (*ui.FirewallPolicySource, diag.Diagnostics) {
					v, diags := firewallPolicyEndpointValuesFrom(ctx, object)
					if diags.HasError() {
						return nil, diags
					}
					return &ui.FirewallPolicySource{
						ZoneID: new(v.ZoneID), MatchingTarget: new(v.MatchingTarget),
						MatchingTargetType: new(v.MatchingTargetType),
						Port:               new(v.Port), PortGroupID: new(v.PortGroupID), IPGroupID: new(v.IPGroupID),
						PortMatchingType: new(v.PortMatchingType),
						MatchMAC:         new(v.MatchMAC), MatchOppositeIPs: new(v.MatchOppositeIPs),
						MatchOppositeNetworks: new(v.MatchOppositeNetworks),
						MatchOppositePorts:    new(v.MatchOppositePorts),
						NetworkIDs:            v.NetworkIDs, ClientMACs: v.ClientMACs,
						IPs: v.IPs,
						MAC: new(v.MAC), MACs: v.MACs, MACGroupID: new(v.MACGroupID),
						Regions: v.Regions, RADIUSUserIDs: v.RADIUSUserIDs,
						UlpUserIDs: v.UlpUserIDs, UlpUserGroupIDs: v.UlpUserGroupIDs,
						WireguardUserIDs: v.WireguardUserIDs,
						Iid:              new(v.Iid), MatchOppositeIid: new(v.MatchOppositeIid),
					}, diags
				},
				Decode: func(ctx context.Context, sdk *ui.FirewallPolicySource) (types.Object, diag.Diagnostics) {
					return firewallPolicyEndpointObjectFrom(ctx, firewallPolicyEndpointValues{
						ZoneID: util.OrZero(sdk.ZoneID), MatchingTarget: util.OrZero(sdk.MatchingTarget),
						MatchingTargetType: util.OrZero(sdk.MatchingTargetType),
						Port:               util.OrZero(sdk.Port), PortGroupID: util.OrZero(sdk.PortGroupID), IPGroupID: util.OrZero(sdk.IPGroupID),
						PortMatchingType: util.OrZero(sdk.PortMatchingType),
						MatchMAC:         util.OrZero(sdk.MatchMAC), MatchOppositeIPs: util.OrZero(sdk.MatchOppositeIPs),
						MatchOppositeNetworks: util.OrZero(sdk.MatchOppositeNetworks),
						MatchOppositePorts:    util.OrZero(sdk.MatchOppositePorts),
						NetworkIDs:            sdk.NetworkIDs, ClientMACs: sdk.ClientMACs,
						IPs: sdk.IPs,
						MAC: util.OrZero(sdk.MAC), MACs: sdk.MACs, MACGroupID: util.OrZero(sdk.MACGroupID),
						Regions: sdk.Regions, RADIUSUserIDs: sdk.RADIUSUserIDs,
						UlpUserIDs: sdk.UlpUserIDs, UlpUserGroupIDs: sdk.UlpUserGroupIDs,
						WireguardUserIDs: sdk.WireguardUserIDs,
						Iid:              util.OrZero(sdk.Iid), MatchOppositeIid: util.OrZero(sdk.MatchOppositeIid),
					}, firewallPolicySourceAttrTypes())
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.FirewallPolicyPatch) *ui.Opt[ui.FirewallPolicySourcePatch] { return &p.Source }, firewallPolicySourcePatch),
			resourcekit.PatchedAs(resourcekit.ObjectField[
				firewallPolicyKitModel, ui.FirewallPolicy, ui.FirewallPolicyDestination,
			]{
				Wire:      "destination",
				Model:     func(m *firewallPolicyKitModel) *types.Object { return &m.Destination },
				SDK:       func(s *ui.FirewallPolicy) **ui.FirewallPolicyDestination { return &s.Destination },
				AttrTypes: firewallPolicyDestinationAttrTypes(),
				Encode: func(ctx context.Context, object types.Object) (*ui.FirewallPolicyDestination, diag.Diagnostics) {
					v, diags := firewallPolicyEndpointValuesFrom(ctx, object)
					if diags.HasError() {
						return nil, diags
					}
					return &ui.FirewallPolicyDestination{
						ZoneID: new(v.ZoneID), MatchingTarget: new(v.MatchingTarget),
						MatchingTargetType: new(v.MatchingTargetType),
						Port:               new(v.Port), PortGroupID: new(v.PortGroupID), IPGroupID: new(v.IPGroupID),
						PortMatchingType:      new(v.PortMatchingType),
						MatchOppositeIPs:      new(v.MatchOppositeIPs),
						MatchOppositeNetworks: new(v.MatchOppositeNetworks),
						MatchOppositePorts:    new(v.MatchOppositePorts),
						NetworkIDs:            v.NetworkIDs,
						IPs:                   v.IPs, WebDomains: v.WebDomains,
						Regions: v.Regions, WebGroupID: new(v.WebGroupID),
						WebMatchingType: new(v.WebMatchingType),
						Iid:             new(v.Iid), MatchOppositeIid: new(v.MatchOppositeIid),
					}, diags
				},
				Decode: func(ctx context.Context, sdk *ui.FirewallPolicyDestination) (types.Object, diag.Diagnostics) {
					return firewallPolicyEndpointObjectFrom(ctx, firewallPolicyEndpointValues{
						ZoneID: util.OrZero(sdk.ZoneID), MatchingTarget: util.OrZero(sdk.MatchingTarget),
						MatchingTargetType: util.OrZero(sdk.MatchingTargetType),
						Port:               util.OrZero(sdk.Port), PortGroupID: util.OrZero(sdk.PortGroupID), IPGroupID: util.OrZero(sdk.IPGroupID),
						PortMatchingType:      util.OrZero(sdk.PortMatchingType),
						MatchOppositeIPs:      util.OrZero(sdk.MatchOppositeIPs),
						MatchOppositeNetworks: util.OrZero(sdk.MatchOppositeNetworks),
						MatchOppositePorts:    util.OrZero(sdk.MatchOppositePorts),
						NetworkIDs:            sdk.NetworkIDs,
						IPs:                   sdk.IPs, WebDomains: sdk.WebDomains,
						Regions: sdk.Regions, WebGroupID: util.OrZero(sdk.WebGroupID),
						WebMatchingType: util.OrZero(sdk.WebMatchingType),
						Iid:             util.OrZero(sdk.Iid), MatchOppositeIid: util.OrZero(sdk.MatchOppositeIid),
					}, firewallPolicyDestinationAttrTypes())
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.FirewallPolicyPatch) *ui.Opt[ui.FirewallPolicyDestinationPatch] { return &p.Destination }, firewallPolicyDestinationPatch),
		}),
		Patch: firewallPolicyPatchBackend(nil, nil),
	}
}

func firewallPolicyPatchBackend(
	client *ui.ApiClient, locks *siteLocks,
) resourcekit.Patcher[firewallPolicyKitModel, ui.FirewallPolicy] {
	create := resourcekit.CreateFrom[firewallPolicyKitModel, ui.FirewallPolicy, ui.FirewallPolicyPatch](client.CreateFirewallPolicy)
	return resourcekit.PatchBackend[firewallPolicyKitModel, ui.FirewallPolicy, ui.FirewallPolicyPatch]{
		Create: func(
			ctx context.Context, site string, c resourcekit.Change[firewallPolicyKitModel], p *ui.FirewallPolicyPatch,
		) (*ui.FirewallPolicy, error) {
			firewallPolicyFillSchedule(ctx, nil, site, "", p)
			defer locks.lock(site)()
			return create(ctx, site, c, p)
		},
		Patch: func(ctx context.Context, site, id string, p *ui.FirewallPolicyPatch) (*ui.FirewallPolicy, error) {
			firewallPolicyFillSchedule(ctx, client.GetFirewallPolicy, site, id, p)
			return client.PatchFirewallPolicy(ctx, site, id, p)
		},
	}
}

func firewallPolicyKitBackend(client *ui.ApiClient, locks *siteLocks) resourcekit.Backend[ui.FirewallPolicy] {
	return resourcekit.Backend[ui.FirewallPolicy]{
		GetID: func(s *ui.FirewallPolicy) string { return s.ID },
		Read: func(ctx context.Context, site, id string) (*ui.FirewallPolicy, error) {
			return client.GetFirewallPolicy(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			defer locks.lock(site)()
			return client.DeleteFirewallPolicy(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.FirewallPolicy, error) {
			return client.ListFirewallPolicy(ctx, site)
		},
	}
}

func firewallPolicyKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_firewall_policy.FirewallPolicyResourceSchema,
		// v1: source and destination port changed from Int64 to String.
		// v2: destination.client_macs, destination.match_mac and
		// source.web_domains removed; the controller doesn't store them.
		Version:  2,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Upgraders: func(_ context.Context, built schema.Schema) map[int64]resource.StateUpgrader {
			// Upgrading against the current schema type is what drops the
			// removed attributes: it keeps only attributes the type declares.
			upgrade := func(rewrite func(map[string]any)) resource.StateUpgrader {
				return resource.StateUpgrader{StateUpgrader: func(
					ctx context.Context,
					req resource.UpgradeStateRequest,
					resp *resource.UpgradeStateResponse,
				) {
					if req.RawState == nil {
						return
					}
					dv, err := util.UpgradeDurationRawState(built.Type().TerraformType(ctx), req.RawState.JSON, rewrite)
					if err != nil {
						resp.Diagnostics.AddError("Failed to upgrade firewall policy state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}}
			}
			return map[int64]resource.StateUpgrader{
				0: upgrade(firewallPolicyUpgradePortV0),
				1: upgrade(func(map[string]any) {}),
			}
		},
		IdentityVersion: 3,
	}
}

func firewallPolicyKitList() resourcekit.ListSpec[ui.FirewallPolicy] {
	return resourcekit.ListSpec[ui.FirewallPolicy]{
		ConfigSchema: resourcekit.ListSchema("firewall policies", []string{"name", "action", "enabled"}),
		DisplayName: func(s *ui.FirewallPolicy) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.FirewallPolicy) string{
			"name":    func(s *ui.FirewallPolicy) string { return util.OrZero(s.Name) },
			"action":  func(s *ui.FirewallPolicy) string { return util.OrZero(s.Action) },
			"enabled": func(s *ui.FirewallPolicy) string { return strconv.FormatBool(util.OrZero(s.Enabled)) },
		},
	}
}
