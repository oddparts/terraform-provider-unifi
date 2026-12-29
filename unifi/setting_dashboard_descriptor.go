package unifi

// The dashboard section descriptor: an unconditional-mirror hydration with
// no specials; widgets is dashboard's own ObjectListField, the same kind
// doh's custom_servers and mgmt's ssh_keys use. See
// setting_mgmt_descriptor.go for the shape every section descriptor
// follows, and setting_doh_descriptor.go for the ObjectListField pattern
// this one repeats.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// dashboardKitSpec maps every attribute of the generated dashboard schema
// (resource_setting/setting_resource_gen.go's "dashboard"
// SingleNestedAttribute) onto settings.Dashboard. layout_preference carries
// a OneOf("auto", "manual") validator that rejects "", so
// resourcekit.ElideProblems' schema-driven rule demands NullZero; widgets
// is Optional+Computed with no zero-rejecting validator of its own kind, so
// it wants KeepZero, same as doh's custom_servers.
//
// Controller fact, not a provider behaviour (measured directly against the
// pinned controller with UpdateSettingFields, outside Terraform, across
// several shapes: a changed value, an unchanged value, and a write that
// doesn't name widgets at all): the first write to dashboard.widgets on a
// document is stored; every write to that document after that drops
// widgets entirely, silently and with no error, no matter which fields
// that later write names. This descriptor sends exactly what the plan
// configures either way; no provider-side write can make a second widgets
// round-trip on this controller, so TestAccSettingResource_dashboardWidgets
// (setting_resource_test.go) covers create and import only, and the
// ordinary create/update/import lifecycle test
// (TestAccSettingResource_dashboard) never configures widgets at all.
func dashboardKitSpec() resourcekit.Spec[settingDashboardModel, settings.Dashboard] {
	return resourcekit.Spec[settingDashboardModel, settings.Dashboard]{
		TypeName: "setting_dashboard",
		Subject:  "Dashboard Setting",
		New:      func() *settings.Dashboard { return &settings.Dashboard{} },
		Fields: resourcekit.Override(settingDashboardGenFields(), []resourcekit.Field[settingDashboardModel, settings.Dashboard]{
			resourcekit.ObjectListField[settingDashboardModel, settings.Dashboard, settings.SettingDashboardWidgets]{
				Wire:      "widgets",
				Model:     func(m *settingDashboardModel) *types.List { return &m.Widgets },
				SDK:       func(s *settings.Dashboard) *[]settings.SettingDashboardWidgets { return &s.Widgets },
				AttrTypes: dashboardWidgetsAttrTypes,
				Encode:    dashboardWidgetEncode,
				Decode:    dashboardWidgetDecode,
				Elide:     resourcekit.KeepZero,
			},
		}),
	}
}

func dashboardWidgetEncode(
	ctx context.Context, object types.Object,
) (settings.SettingDashboardWidgets, diag.Diagnostics) {
	var model dashboardWidgetsModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return settings.SettingDashboardWidgets{
		Enabled: model.Enabled.ValueBool(),
		Name:    model.Name.ValueString(),
	}, diags
}

func dashboardWidgetDecode(
	ctx context.Context, element settings.SettingDashboardWidgets,
) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, dashboardWidgetsAttrTypes, dashboardWidgetsModel{
		Enabled: types.BoolValue(element.Enabled),
		Name:    types.StringValue(element.Name),
	})
}

// dashboardKitBackend binds dashboardKitSpec to a client: Read is
// GetSetting[*Dashboard], UpdateFields is the masked UpdateSettingFields --
// naming only the fields the plan set.
func dashboardKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.Dashboard] {
	return resourcekit.Backend[settings.Dashboard]{
		Read: func(ctx context.Context, site, _ string) (*settings.Dashboard, error) {
			_, dashboard, err := ui.GetSetting[*settings.Dashboard](client, ctx, site)
			if err != nil {
				return nil, err
			}
			return dashboard, nil
		},
		UpdateFields: func(
			ctx context.Context, site string, in *settings.Dashboard, fields ...string,
		) (*settings.Dashboard, error) {
			if err := client.UpdateSettingFields(ctx, site, in, fields...); err != nil {
				return nil, err
			}
			return in, nil
		},
	}
}

// dashboardKitSection builds the dashboard entry for settingResource's
// Sections, bound to client via settingKitSections, which calls it with
// r.client.ApiClient.
func dashboardKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := dashboardKitSpec()
	spec.Backend = dashboardKitBackend(client)
	return resourcekit.SpecSection[settingResourceModel, settingDashboardModel, settings.Dashboard]{
		SectionName: "dashboard",
		Get:         func(m *settingResourceModel) *types.Object { return &m.Dashboard },
		Set:         func(m *settingResourceModel, o types.Object) { m.Dashboard = o },
		AttrTypes:   dashboardAttrTypes,
		Spec:        spec,
	}
}
