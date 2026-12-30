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
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// dashboardKitSpec maps every attribute of the generated dashboard schema
// (resource_setting/setting_resource_gen.go's "dashboard"
// SingleNestedAttribute) onto settings.Dashboard. layout_preference carries
// a OneOf("auto", "manual") validator that rejects "", so
// resourcekit.DerivedElide's schema-driven rule demands NullZero; widgets
// is Optional+Computed with no zero-rejecting validator of its own kind, so
// it wants KeepZero, same as doh's custom_servers.
func dashboardKitSpec() resourcekit.Spec[settingDashboardModel, settings.Dashboard] {
	return resourcekit.Spec[settingDashboardModel, settings.Dashboard]{
		TypeName: "setting_dashboard",
		Subject:  "Dashboard Setting",
		New:      func() *settings.Dashboard { return &settings.Dashboard{} },
		Fields: resourcekit.Override(settingDashboardGenFields(), []resourcekit.Field[settingDashboardModel, settings.Dashboard]{
			resourcekit.PatchedSlice(resourcekit.ObjectListField[settingDashboardModel, settings.Dashboard, settings.SettingDashboardWidgets]{
				Wire:      "widgets",
				Model:     func(m *settingDashboardModel) *types.List { return &m.Widgets },
				SDK:       func(s *settings.Dashboard) *[]settings.SettingDashboardWidgets { return &s.Widgets },
				AttrTypes: dashboardWidgetsAttrTypes,
				Encode:    dashboardWidgetEncode,
				Decode:    dashboardWidgetDecode,
				Elide:     resourcekit.KeepZero,
			}, func(p *settings.DashboardPatch) *ui.OptSlice[settings.SettingDashboardWidgets] { return &p.Widgets }),
		}),
		Patch: dashboardPatcher(nil),
	}
}

func dashboardPatcher(client *ui.ApiClient) resourcekit.Patcher[settingDashboardModel, settings.Dashboard] {
	return resourcekit.PatchBackend[settingDashboardModel, settings.Dashboard, settings.DashboardPatch]{
		Patch: func(ctx context.Context, site, _ string, p *settings.DashboardPatch) (*settings.Dashboard, error) {
			return patchSetting[settings.Dashboard](ctx, client, site, p)
		},
		// The controller drops widgets unless the layout is manual, so send
		// the layout the web UI would when the configuration leaves it out.
		Complete: func(
			_ context.Context, _, _ string, c resourcekit.Change[settingDashboardModel], p *settings.DashboardPatch,
		) error {
			if widgets, _ := p.Widgets.Get(); len(widgets) > 0 && !known(c.Plan.LayoutPreference) {
				p.LayoutPreference = ui.Set("manual")
			}
			return nil
		},
	}
}

func dashboardWidgetEncode(
	ctx context.Context, object types.Object,
) (settings.SettingDashboardWidgets, diag.Diagnostics) {
	var model dashboardWidgetsModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return settings.SettingDashboardWidgets{
		Enabled: new(model.Enabled.ValueBool()),
		Name:    new(model.Name.ValueString()),
	}, diags
}

func dashboardWidgetDecode(
	ctx context.Context, element settings.SettingDashboardWidgets,
) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, dashboardWidgetsAttrTypes, dashboardWidgetsModel{
		Enabled: types.BoolValue(util.OrZero(element.Enabled)),
		Name:    types.StringValue(util.OrZero(element.Name)),
	})
}

// dashboardKitBackend reads the section; the Spec's Patch writes it.
func dashboardKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.Dashboard] {
	return resourcekit.Backend[settings.Dashboard]{
		Read: func(ctx context.Context, site, _ string) (*settings.Dashboard, error) {
			_, dashboard, err := ui.GetSetting[*settings.Dashboard](client, ctx, site)
			if err != nil {
				return nil, err
			}
			return dashboard, nil
		},
	}
}

// dashboardKitSection builds the dashboard entry for settingResource's
// Sections, bound to client via settingKitSections, which calls it with
// r.client.ApiClient.
func dashboardKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := dashboardKitSpec()
	spec.Backend = dashboardKitBackend(client)
	spec.Patch = dashboardPatcher(client)
	return resourcekit.SpecSection[settingResourceModel, settingDashboardModel, settings.Dashboard]{
		SectionName: "dashboard",
		Get:         func(m *settingResourceModel) *types.Object { return &m.Dashboard },
		Set:         func(m *settingResourceModel, o types.Object) { m.Dashboard = o },
		AttrTypes:   dashboardAttrTypes,
		Spec:        spec,
	}
}
