package unifi

import (
	"cmp"
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_content_filtering "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_content_filtering"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// The unifi_content_filtering descriptor is derived from the controller's
// ContentFiltering definition. The scalars and the six string lists are
// emitted into content_filtering_descriptor_gen.go, as is the schedule
// element model. The hand judgment kept here is schedule's encode/decode: a
// single_nested object over *ui.ContentFilteringSchedule, the same shape
// ospf_router's areas and interfaces carry one nesting level down.
//
// categories, name and schedule are required on create -- behavior.json's
// writes.ContentFiltering, not a hand decision. All three are top-level
// wires, forced required by the compiler.
//
// The create path is POST v2/api/site/{site}/content-filtering/create: the
// one collection in this pipeline whose create verb lands on a /create
// suffix rather than the bare collection path (nat's and ospf_router's do
// not). That is an SDK client fact -- CreateContentFiltering already dials
// it -- not something this descriptor encodes.

// contentFilteringScheduleToAPI encodes the schedule object. Every member goes
// out on every update, the Computed-only ones included. Their plan value is the prior state's (UseNonNullStateForUnknown), so a date or
// time range set in the controller's UI is sent back unchanged rather than
// cleared.
func contentFilteringScheduleToAPI(
	ctx context.Context, object types.Object,
) (*ui.ContentFilteringSchedule, diag.Diagnostics) {
	var diags diag.Diagnostics
	var m contentFilteringScheduleModel
	diags.Append(object.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}
	out := &ui.ContentFilteringSchedule{
		Date:           new(m.Date.ValueString()),
		DateEnd:        new(m.DateEnd.ValueString()),
		DateStart:      new(m.DateStart.ValueString()),
		Mode:           new(m.Mode.ValueString()),
		TimeAllDay:     new(m.TimeAllDay.ValueBool()),
		TimeRangeEnd:   new(m.TimeRangeEnd.ValueString()),
		TimeRangeStart: new(m.TimeRangeStart.ValueString()),
	}
	if !m.RepeatOnDays.IsNull() && !m.RepeatOnDays.IsUnknown() {
		diags.Append(m.RepeatOnDays.ElementsAs(ctx, &out.RepeatOnDays, false)...)
	}
	return out, diags
}

func contentFilteringSchedulePatch(s ui.ContentFilteringSchedule) ui.ContentFilteringSchedulePatch {
	return ui.ContentFilteringSchedulePatch{
		Date:           setOrDelete(util.OrZero(s.Date)),
		DateEnd:        setOrDelete(util.OrZero(s.DateEnd)),
		DateStart:      setOrDelete(util.OrZero(s.DateStart)),
		Mode:           setOrDelete(util.OrZero(s.Mode)),
		RepeatOnDays:   setOrDeleteSlice(s.RepeatOnDays),
		TimeAllDay:     ui.Set(util.OrZero(s.TimeAllDay)),
		TimeRangeEnd:   setOrDelete(util.OrZero(s.TimeRangeEnd)),
		TimeRangeStart: setOrDelete(util.OrZero(s.TimeRangeStart)),
	}
}

// contentFilteringScheduleFromAPI decodes the schedule object. Every string
// member and repeat_on_days carry omitempty on the wire, so an empty value
// comes back null rather than a configured empty. time_all_day is always
// sent, so a false is a value.
func contentFilteringScheduleFromAPI(
	ctx context.Context, sdk *ui.ContentFilteringSchedule,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	days := types.ListNull(types.StringType)
	if len(sdk.RepeatOnDays) > 0 {
		var d diag.Diagnostics
		days, d = types.ListValueFrom(ctx, types.StringType, sdk.RepeatOnDays)
		diags.Append(d...)
	}
	object, d := types.ObjectValueFrom(ctx, contentFilteringScheduleAttrTypes, contentFilteringScheduleModel{
		Date:           util.StringValueOrNull(sdk.Date),
		DateEnd:        util.StringValueOrNull(sdk.DateEnd),
		DateStart:      util.StringValueOrNull(sdk.DateStart),
		Mode:           util.StringValueOrNull(sdk.Mode),
		RepeatOnDays:   days,
		TimeAllDay:     types.BoolValue(util.OrZero(sdk.TimeAllDay)),
		TimeRangeEnd:   util.StringValueOrNull(sdk.TimeRangeEnd),
		TimeRangeStart: util.StringValueOrNull(sdk.TimeRangeStart),
	})
	diags.Append(d...)
	return object, diags
}

func contentFilteringKitSpec() resourcekit.Spec[contentFilteringKitModel, ui.ContentFiltering] {
	return resourcekit.Spec[contentFilteringKitModel, ui.ContentFiltering]{
		TypeName: "content_filtering",
		Subject:  "Content Filtering Policy",
		IDWire:   "_id",
		New:      func() *ui.ContentFiltering { return &ui.ContentFiltering{} },
		ID:       func(m *contentFilteringKitModel) *types.String { return &m.ID },
		Site:     func(m *contentFilteringKitModel) *types.String { return &m.Site },
		Timeouts: func(m *contentFilteringKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(contentFilteringGenFields(), []resourcekit.Field[contentFilteringKitModel, ui.ContentFiltering]{
			// Computed-only: go-unifi publishes no write evidence for it.
			resourcekit.ReadOnly[contentFilteringKitModel, ui.ContentFiltering](
				resourcekit.ObjectField[contentFilteringKitModel, ui.ContentFiltering, ui.ContentFilteringCloudTemplate]{
					Wire:      "cloud_template",
					Model:     func(m *contentFilteringKitModel) *types.Object { return &m.CloudTemplate },
					SDK:       func(s *ui.ContentFiltering) **ui.ContentFilteringCloudTemplate { return &s.CloudTemplate },
					AttrTypes: contentFilteringCloudTemplateAttrTypes,
					Encode: func(context.Context, types.Object) (*ui.ContentFilteringCloudTemplate, diag.Diagnostics) {
						return nil, nil
					},
					Decode: func(ctx context.Context, e *ui.ContentFilteringCloudTemplate) (types.Object, diag.Diagnostics) {
						return types.ObjectValueFrom(ctx, contentFilteringCloudTemplateAttrTypes,
							contentFilteringCloudTemplateModel(cloudTemplateModelOf(cloudTemplateValues(*e))))
					},
					Elide: resourcekit.KeepZero,
				}),
			resourcekit.PatchedAs(resourcekit.ObjectField[contentFilteringKitModel, ui.ContentFiltering, ui.ContentFilteringSchedule]{
				Wire:      "schedule",
				Model:     func(m *contentFilteringKitModel) *types.Object { return &m.Schedule },
				SDK:       func(s *ui.ContentFiltering) **ui.ContentFilteringSchedule { return &s.Schedule },
				AttrTypes: contentFilteringScheduleAttrTypes,
				Encode:    contentFilteringScheduleToAPI,
				Decode:    contentFilteringScheduleFromAPI,
				Elide:     resourcekit.KeepZero,
			}, func(p *ui.ContentFilteringPatch) *ui.Opt[ui.ContentFilteringSchedulePatch] { return &p.Schedule },
				contentFilteringSchedulePatch),
		}),
		// Seeded here as well as in contentFilteringKitBackend, because
		// Configure binds the real Backend and a unit test calling ToModel on
		// an unconfigured spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.ContentFiltering]{
			GetID: func(s *ui.ContentFiltering) string { return s.ID },
		},
		Patch: contentFilteringPatchBackend(nil),
	}
}

func contentFilteringKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_content_filtering.ContentFilteringResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

func contentFilteringKitList() resourcekit.ListSpec[ui.ContentFiltering] {
	return resourcekit.ListSpec[ui.ContentFiltering]{
		ConfigSchema: resourcekit.ListSchema("content filtering rules", []string{"name", "enabled"}),
		DisplayName: func(s *ui.ContentFiltering) string {
			return cmp.Or(util.OrZero(s.Name), s.ID)
		},
		Filters: map[string]func(*ui.ContentFiltering) string{
			"name":    func(s *ui.ContentFiltering) string { return util.OrZero(s.Name) },
			"enabled": func(s *ui.ContentFiltering) string { return strconv.FormatBool(util.OrZero(s.Enabled)) },
		},
	}
}

func contentFilteringKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.ContentFiltering] {
	return resourcekit.Backend[ui.ContentFiltering]{
		Read: func(ctx context.Context, site, id string) (*ui.ContentFiltering, error) {
			return client.GetContentFiltering(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteContentFiltering(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.ContentFiltering, error) {
			return client.ListContentFiltering(ctx, site)
		},
		GetID: func(s *ui.ContentFiltering) string { return s.ID },
	}
}

func contentFilteringPatchBackend(client *ui.ApiClient) resourcekit.Patcher[contentFilteringKitModel, ui.ContentFiltering] {
	return resourcekit.PatchBackend[contentFilteringKitModel, ui.ContentFiltering, ui.ContentFilteringPatch]{
		Create: resourcekit.CreateFrom[contentFilteringKitModel, ui.ContentFiltering, ui.ContentFilteringPatch](client.CreateContentFiltering),
		Patch:  client.PatchContentFiltering,
	}
}
