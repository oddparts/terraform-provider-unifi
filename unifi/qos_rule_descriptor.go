package unifi

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_qos_rule "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_qos_rule"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// What the controller holds for a rule without a schedule or a burst. It
// refuses a rule with no schedule.
const (
	qosRuleScheduleAlways = "ALWAYS"
	qosRuleBurstOff       = "OFF"
)

func qosRuleKitSpec() resourcekit.Spec[qosRuleKitModel, ui.QOSRule] {
	return resourcekit.Spec[qosRuleKitModel, ui.QOSRule]{
		TypeName: "qos_rule",
		Subject:  "QoS Rule",
		IDWire:   "_id",
		New:      func() *ui.QOSRule { return &ui.QOSRule{} },
		ID:       func(m *qosRuleKitModel) *types.String { return &m.ID },
		Site:     func(m *qosRuleKitModel) *types.String { return &m.Site },
		Timeouts: func(m *qosRuleKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(qosRuleGenFields(), []resourcekit.Field[qosRuleKitModel, ui.QOSRule]{
			// The controller assigns index and ignores one sent to it.
			resourcekit.ReadOnly[qosRuleKitModel, ui.QOSRule](
				resourcekit.Int64PtrField[qosRuleKitModel, ui.QOSRule]{
					Wire:  "index",
					Model: func(m *qosRuleKitModel) *types.Int64 { return &m.Index },
					SDK:   func(s *ui.QOSRule) **int64 { return &s.Index },
				},
			),
			qosRuleBurstField("download_burst",
				func(m *qosRuleKitModel) *types.String { return &m.DownloadBurst },
				func(s *ui.QOSRule) **string { return &s.DownloadBurst },
				func(p *ui.QOSRulePatch) *ui.Opt[string] { return &p.DownloadBurst }),
			qosRuleBurstField("upload_burst",
				func(m *qosRuleKitModel) *types.String { return &m.UploadBurst },
				func(s *ui.QOSRule) **string { return &s.UploadBurst },
				func(p *ui.QOSRulePatch) *ui.Opt[string] { return &p.UploadBurst }),
			resourcekit.Extend(resourcekit.PatchedAs(resourcekit.ObjectField[qosRuleKitModel, ui.QOSRule, ui.QOSRuleSchedule]{
				Wire:      "schedule",
				Model:     func(m *qosRuleKitModel) *types.Object { return &m.Schedule },
				SDK:       func(s *ui.QOSRule) **ui.QOSRuleSchedule { return &s.Schedule },
				AttrTypes: qosRuleScheduleAttrTypes,
				Encode:    qosRuleScheduleToAPI,
				Decode:    qosRuleScheduleFromAPI,
				Elide:     resourcekit.NullZero,
			}, func(p *ui.QOSRulePatch) *ui.Opt[ui.QOSRuleSchedulePatch] { return &p.Schedule }, qosRuleSchedulePatch),
				qosRuleWriteNoSchedule, qosRuleReadNoSchedule),
			resourcekit.PatchedAs(resourcekit.ObjectField[qosRuleKitModel, ui.QOSRule, ui.QOSRuleSource]{
				Wire:      "source",
				Model:     func(m *qosRuleKitModel) *types.Object { return &m.Source },
				SDK:       func(s *ui.QOSRule) **ui.QOSRuleSource { return &s.Source },
				AttrTypes: qosRuleSourceAttrTypes,
				Encode:    qosRuleSourceToAPI,
				Decode:    qosRuleSourceFromAPI,
				Elide:     resourcekit.KeepZero,
			}, func(p *ui.QOSRulePatch) *ui.Opt[ui.QOSRuleSourcePatch] { return &p.Source },
				func(v ui.QOSRuleSource) ui.QOSRuleSourcePatch {
					return ui.QOSRuleSourcePatch{
						MatchingTarget: setOrDelete(util.OrZero(v.MatchingTarget)),
						ClientMACs:     setOrDeleteSlice(v.ClientMACs),
						NetworkIDs:     setOrDeleteSlice(v.NetworkIDs),
					}
				}),
			resourcekit.PatchedAs(resourcekit.ObjectField[qosRuleKitModel, ui.QOSRule, ui.QOSRuleDestination]{
				Wire:      "destination",
				Model:     func(m *qosRuleKitModel) *types.Object { return &m.Destination },
				SDK:       func(s *ui.QOSRule) **ui.QOSRuleDestination { return &s.Destination },
				AttrTypes: qosRuleDestinationAttrTypes,
				Encode:    qosRuleDestinationToAPI,
				Decode:    qosRuleDestinationFromAPI,
				Elide:     resourcekit.KeepZero,
			}, func(p *ui.QOSRulePatch) *ui.Opt[ui.QOSRuleDestinationPatch] { return &p.Destination }, qosRuleDestinationPatch),
		}),
		Patch: qosRulePatchBackend(nil),
		Backend: resourcekit.Backend[ui.QOSRule]{
			GetID: func(s *ui.QOSRule) string { return s.ID },
		},
	}
}

// qosRuleBurstField maps a burst that is OFF on the controller and unset in
// the configuration.
func qosRuleBurstField(
	wire string,
	model func(*qosRuleKitModel) *types.String,
	sdk func(*ui.QOSRule) **string,
	patch func(*ui.QOSRulePatch) *ui.Opt[string],
) resourcekit.Field[qosRuleKitModel, ui.QOSRule] {
	return resourcekit.Extend(resourcekit.Patched(resourcekit.StringField[qosRuleKitModel, ui.QOSRule]{
		Wire: wire, Model: model, SDK: sdk, Elide: resourcekit.NullZero,
	}, patch),
		func(_ context.Context, c resourcekit.Change[qosRuleKitModel], p *ui.QOSRulePatch) diag.Diagnostics {
			if model(c.Next).IsNull() {
				*patch(p) = ui.Set(qosRuleBurstOff)
			}
			return nil
		},
		func(_ context.Context, s *ui.QOSRule, in resourcekit.Received[qosRuleKitModel], m *qosRuleKitModel) diag.Diagnostics {
			if model(&in.Known).IsNull() && util.OrZero(*sdk(s)) == qosRuleBurstOff {
				*model(m) = types.StringNull()
			}
			return nil
		})
}

func qosRuleWriteNoSchedule(
	_ context.Context, c resourcekit.Change[qosRuleKitModel], p *ui.QOSRulePatch,
) diag.Diagnostics {
	if c.Next.Schedule.IsNull() {
		p.Schedule = ui.Set(qosRuleSchedulePatch(ui.QOSRuleSchedule{Mode: new(qosRuleScheduleAlways)}))
	}
	return nil
}

func qosRuleReadNoSchedule(
	_ context.Context, s *ui.QOSRule, in resourcekit.Received[qosRuleKitModel], m *qosRuleKitModel,
) diag.Diagnostics {
	if in.Known.Schedule.IsNull() && s.Schedule != nil && util.OrZero(s.Schedule.Mode) == qosRuleScheduleAlways {
		m.Schedule = types.ObjectNull(qosRuleScheduleAttrTypes)
	}
	return nil
}

func qosRuleScheduleToAPI(ctx context.Context, object types.Object) (*ui.QOSRuleSchedule, diag.Diagnostics) {
	var m qosRuleScheduleModel
	diags := object.As(ctx, &m, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	out := &ui.QOSRuleSchedule{
		Mode: m.Mode.ValueStringPointer(), Date: m.Date.ValueStringPointer(),
		DateStart: m.DateStart.ValueStringPointer(), DateEnd: m.DateEnd.ValueStringPointer(),
		TimeAllDay:     m.TimeAllDay.ValueBoolPointer(),
		TimeRangeStart: m.TimeRangeStart.ValueStringPointer(), TimeRangeEnd: m.TimeRangeEnd.ValueStringPointer(),
	}
	diags.Append(m.RepeatOnDays.ElementsAs(ctx, &out.RepeatOnDays, false)...)
	return out, diags
}

func qosRuleScheduleFromAPI(ctx context.Context, sdk *ui.QOSRuleSchedule) (types.Object, diag.Diagnostics) {
	days, diags := qosRuleList(ctx, types.StringType, sdk.RepeatOnDays)
	object, d := types.ObjectValueFrom(ctx, qosRuleScheduleAttrTypes, qosRuleScheduleModel{
		Mode: util.StringValueOrNull(sdk.Mode), Date: util.StringValueOrNull(sdk.Date),
		DateStart: util.StringValueOrNull(sdk.DateStart), DateEnd: util.StringValueOrNull(sdk.DateEnd),
		RepeatOnDays:   days,
		TimeAllDay:     types.BoolValue(util.OrZero(sdk.TimeAllDay)),
		TimeRangeStart: util.StringValueOrNull(sdk.TimeRangeStart), TimeRangeEnd: util.StringValueOrNull(sdk.TimeRangeEnd),
	})
	diags.Append(d...)
	return object, diags
}

func qosRuleSchedulePatch(v ui.QOSRuleSchedule) ui.QOSRuleSchedulePatch {
	return ui.QOSRuleSchedulePatch{
		Mode: setOrDelete(util.OrZero(v.Mode)), Date: setOrDelete(util.OrZero(v.Date)),
		DateStart: setOrDelete(util.OrZero(v.DateStart)), DateEnd: setOrDelete(util.OrZero(v.DateEnd)),
		RepeatOnDays: setOrDeleteSlice(v.RepeatOnDays), TimeAllDay: ui.Set(util.OrZero(v.TimeAllDay)),
		TimeRangeStart: setOrDelete(util.OrZero(v.TimeRangeStart)), TimeRangeEnd: setOrDelete(util.OrZero(v.TimeRangeEnd)),
	}
}

func qosRuleSourceToAPI(ctx context.Context, object types.Object) (*ui.QOSRuleSource, diag.Diagnostics) {
	var m qosRuleSourceModel
	diags := object.As(ctx, &m, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	out := &ui.QOSRuleSource{MatchingTarget: m.MatchingTarget.ValueStringPointer()}
	diags.Append(m.ClientMacs.ElementsAs(ctx, &out.ClientMACs, false)...)
	diags.Append(m.NetworkIDs.ElementsAs(ctx, &out.NetworkIDs, false)...)
	return out, diags
}

func qosRuleSourceFromAPI(ctx context.Context, sdk *ui.QOSRuleSource) (types.Object, diag.Diagnostics) {
	macs, diags := qosRuleList(ctx, types.StringType, sdk.ClientMACs)
	networks, d := qosRuleList(ctx, types.StringType, sdk.NetworkIDs)
	diags.Append(d...)
	object, d := types.ObjectValueFrom(ctx, qosRuleSourceAttrTypes, qosRuleSourceModel{
		MatchingTarget: util.StringValueOrNull(sdk.MatchingTarget), ClientMacs: macs, NetworkIDs: networks,
	})
	diags.Append(d...)
	return object, diags
}

// qosRuleDestinationToAPI derives matching_target_type, port_matching_type
// and web_matching_type, which follow from the attributes that are set.
func qosRuleDestinationToAPI(ctx context.Context, object types.Object) (*ui.QOSRuleDestination, diag.Diagnostics) {
	var m qosRuleDestinationModel
	diags := object.As(ctx, &m, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	out := &ui.QOSRuleDestination{
		MatchingTarget: m.MatchingTarget.ValueStringPointer(),
		IPGroupID:      m.IPGroupID.ValueStringPointer(),
		Iid:            m.Iid.ValueStringPointer(),
		Port:           m.Port.ValueStringPointer(),
		PortGroupID:    m.PortGroupID.ValueStringPointer(),
		WebGroupID:     m.WebGroupID.ValueStringPointer(),
	}
	for _, list := range []struct {
		from types.List
		into any
	}{
		{m.AppIDs, &out.AppIDs},
		{m.AppCategoryIDs, &out.AppCategoryIDs},
		{m.IPs, &out.IPs},
		{m.Regions, &out.Regions},
		{m.WebDomains, &out.WebDomains},
	} {
		diags.Append(list.from.ElementsAs(ctx, list.into, false)...)
	}
	switch m.MatchingTarget.ValueString() {
	case "IP", "IID", "WEB":
		out.MatchingTargetType = new("SPECIFIC")
		if util.OrZero(out.IPGroupID) != "" || util.OrZero(out.WebGroupID) != "" {
			out.MatchingTargetType = new("OBJECT")
		}
	}
	if m.MatchingTarget.ValueString() == "WEB" {
		out.WebMatchingType = new("CUSTOM")
	}
	switch {
	case util.OrZero(out.Port) != "":
		out.PortMatchingType = new("SPECIFIC")
	case util.OrZero(out.PortGroupID) != "":
		out.PortMatchingType = new("OBJECT")
	default:
		out.PortMatchingType = new("ANY")
	}
	return out, diags
}

func qosRuleDestinationFromAPI(ctx context.Context, sdk *ui.QOSRuleDestination) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := qosRuleDestinationModel{
		MatchingTarget: util.StringValueOrNull(sdk.MatchingTarget),
		IPGroupID:      util.StringValueOrNull(sdk.IPGroupID),
		Iid:            util.StringValueOrNull(sdk.Iid),
		Port:           util.StringValueOrNull(sdk.Port),
		PortGroupID:    util.StringValueOrNull(sdk.PortGroupID),
		WebGroupID:     util.StringValueOrNull(sdk.WebGroupID),
	}
	for _, list := range []struct {
		into *types.List
		read func() (types.List, diag.Diagnostics)
	}{
		{&m.AppIDs, func() (types.List, diag.Diagnostics) { return qosRuleList(ctx, types.Int64Type, sdk.AppIDs) }},
		{&m.AppCategoryIDs, func() (types.List, diag.Diagnostics) { return qosRuleList(ctx, types.Int64Type, sdk.AppCategoryIDs) }},
		{&m.IPs, func() (types.List, diag.Diagnostics) { return qosRuleList(ctx, types.StringType, sdk.IPs) }},
		{&m.Regions, func() (types.List, diag.Diagnostics) { return qosRuleList(ctx, types.StringType, sdk.Regions) }},
		{&m.WebDomains, func() (types.List, diag.Diagnostics) { return qosRuleList(ctx, types.StringType, sdk.WebDomains) }},
	} {
		value, d := list.read()
		diags.Append(d...)
		*list.into = value
	}
	object, d := types.ObjectValueFrom(ctx, qosRuleDestinationAttrTypes, m)
	diags.Append(d...)
	return object, diags
}

func qosRuleDestinationPatch(v ui.QOSRuleDestination) ui.QOSRuleDestinationPatch {
	return ui.QOSRuleDestinationPatch{
		MatchingTarget:     setOrDelete(util.OrZero(v.MatchingTarget)),
		MatchingTargetType: setOrDelete(util.OrZero(v.MatchingTargetType)),
		AppIDs:             setOrDeleteSlice(v.AppIDs), AppCategoryIDs: setOrDeleteSlice(v.AppCategoryIDs),
		IPs: setOrDeleteSlice(v.IPs), IPGroupID: setOrDelete(util.OrZero(v.IPGroupID)),
		Iid: setOrDelete(util.OrZero(v.Iid)), Regions: setOrDeleteSlice(v.Regions),
		WebDomains: setOrDeleteSlice(v.WebDomains), WebGroupID: setOrDelete(util.OrZero(v.WebGroupID)),
		WebMatchingType:  setOrDelete(util.OrZero(v.WebMatchingType)),
		PortMatchingType: setOrDelete(util.OrZero(v.PortMatchingType)),
		Port:             setOrDelete(util.OrZero(v.Port)), PortGroupID: setOrDelete(util.OrZero(v.PortGroupID)),
	}
}

// qosRuleList reads an empty list as null: the controller returns both for a
// list the rule does not use.
func qosRuleList[T any](ctx context.Context, element attr.Type, values []T) (types.List, diag.Diagnostics) {
	if len(values) == 0 {
		return types.ListNull(element), nil
	}
	return types.ListValueFrom(ctx, element, values)
}

func qosRuleKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_qos_rule.QosRuleResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

func qosRuleKitList() resourcekit.ListSpec[ui.QOSRule] {
	return resourcekit.ListSpec[ui.QOSRule]{
		ConfigSchema: resourcekit.ListSchema("QoS rules", []string{"name", "objective", "enabled"}),
		DisplayName: func(s *ui.QOSRule) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.QOSRule) string{
			"name":      func(s *ui.QOSRule) string { return util.OrZero(s.Name) },
			"objective": func(s *ui.QOSRule) string { return util.OrZero(s.Objective) },
			"enabled":   func(s *ui.QOSRule) string { return strconv.FormatBool(util.OrZero(s.Enabled)) },
		},
	}
}

func qosRuleKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.QOSRule] {
	return resourcekit.Backend[ui.QOSRule]{
		Read:   client.GetQOSRule,
		Delete: client.DeleteQOSRule,
		List:   client.ListQOSRule,
		GetID:  func(s *ui.QOSRule) string { return s.ID },
	}
}

func qosRulePatchBackend(client *ui.ApiClient) resourcekit.Patcher[qosRuleKitModel, ui.QOSRule] {
	return resourcekit.PatchBackend[qosRuleKitModel, ui.QOSRule, ui.QOSRulePatch]{
		Create: resourcekit.CreateFrom[qosRuleKitModel, ui.QOSRule, ui.QOSRulePatch](client.CreateQOSRule),
		Patch:  client.PatchQOSRule,
	}
}
