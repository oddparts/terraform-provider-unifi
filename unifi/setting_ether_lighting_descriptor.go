package unifi

// The ether_lighting section descriptor: an unconditional-mirror hydration
// with no specials; network_overrides and speed_overrides are
// ether_lighting's own ObjectListFields, the same kind doh's
// custom_servers and mgmt's ssh_keys use. See setting_mgmt_descriptor.go
// for the shape every section descriptor follows, and
// setting_doh_descriptor.go for the ObjectListField pattern this one
// repeats twice.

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

// etherLightingKitSpec maps every attribute of the generated ether_lighting
// schema (resource_setting/setting_resource_gen.go's "ether_lighting"
// SingleNestedAttribute) onto settings.EtherLighting. Both lists are
// Optional+Computed with no zero-rejecting validator of their own kind, so
// they want KeepZero, same as doh's custom_servers.
func etherLightingKitSpec() resourcekit.Spec[settingEtherLightingModel, settings.EtherLighting] {
	return resourcekit.Spec[settingEtherLightingModel, settings.EtherLighting]{
		TypeName: "setting_ether_lighting",
		Subject:  "Ethernet Lighting Setting",
		New:      func() *settings.EtherLighting { return &settings.EtherLighting{} },
		Fields: resourcekit.Override(settingEtherLightingGenFields(), []resourcekit.Field[settingEtherLightingModel, settings.EtherLighting]{
			resourcekit.PatchedSlice(resourcekit.ObjectListField[
				settingEtherLightingModel, settings.EtherLighting, settings.SettingEtherLightingNetworkOverrides,
			]{
				Wire:  "network_overrides",
				Model: func(m *settingEtherLightingModel) *types.List { return &m.NetworkOverrides },
				SDK: func(s *settings.EtherLighting) *[]settings.SettingEtherLightingNetworkOverrides {
					return &s.NetworkOverrides
				},
				AttrTypes: etherLightingNetworkOverridesAttrTypes,
				Encode:    etherLightingNetworkOverrideEncode,
				Decode:    etherLightingNetworkOverrideDecode,
				Elide:     resourcekit.KeepZero,
			}, func(p *settings.EtherLightingPatch) *ui.OptSlice[settings.SettingEtherLightingNetworkOverrides] {
				return &p.NetworkOverrides
			}),
			resourcekit.PatchedSlice(resourcekit.ObjectListField[
				settingEtherLightingModel, settings.EtherLighting, settings.SettingEtherLightingSpeedOverrides,
			]{
				Wire:  "speed_overrides",
				Model: func(m *settingEtherLightingModel) *types.List { return &m.SpeedOverrides },
				SDK: func(s *settings.EtherLighting) *[]settings.SettingEtherLightingSpeedOverrides {
					return &s.SpeedOverrides
				},
				AttrTypes: etherLightingSpeedOverridesAttrTypes,
				Encode:    etherLightingSpeedOverrideEncode,
				Decode:    etherLightingSpeedOverrideDecode,
				Elide:     resourcekit.KeepZero,
			}, func(p *settings.EtherLightingPatch) *ui.OptSlice[settings.SettingEtherLightingSpeedOverrides] {
				return &p.SpeedOverrides
			}),
		}),
		Patch: settingPatcher[settingEtherLightingModel, settings.EtherLighting, settings.EtherLightingPatch](nil),
	}
}

func etherLightingNetworkOverrideEncode(
	ctx context.Context, object types.Object,
) (settings.SettingEtherLightingNetworkOverrides, diag.Diagnostics) {
	var model etherLightingNetworkOverridesModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return settings.SettingEtherLightingNetworkOverrides{
		Key:         new(model.Key.ValueString()),
		RawColorHex: new(model.RawColorHex.ValueString()),
	}, diags
}

func etherLightingNetworkOverrideDecode(
	ctx context.Context, element settings.SettingEtherLightingNetworkOverrides,
) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, etherLightingNetworkOverridesAttrTypes, etherLightingNetworkOverridesModel{
		Key:         types.StringValue(util.OrZero(element.Key)),
		RawColorHex: types.StringValue(util.OrZero(element.RawColorHex)),
	})
}

func etherLightingSpeedOverrideEncode(
	ctx context.Context, object types.Object,
) (settings.SettingEtherLightingSpeedOverrides, diag.Diagnostics) {
	var model etherLightingSpeedOverridesModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return settings.SettingEtherLightingSpeedOverrides{
		Key:         new(model.Key.ValueString()),
		RawColorHex: new(model.RawColorHex.ValueString()),
	}, diags
}

func etherLightingSpeedOverrideDecode(
	ctx context.Context, element settings.SettingEtherLightingSpeedOverrides,
) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, etherLightingSpeedOverridesAttrTypes, etherLightingSpeedOverridesModel{
		Key:         types.StringValue(util.OrZero(element.Key)),
		RawColorHex: types.StringValue(util.OrZero(element.RawColorHex)),
	})
}

func etherLightingKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	return settingSection[settingEtherLightingModel, settings.EtherLighting, settings.EtherLightingPatch](
		"ether_lighting",
		func(m *settingResourceModel) *types.Object { return &m.EtherLighting },
		func(m *settingResourceModel, o types.Object) { m.EtherLighting = o },
		etherLightingAttrTypes, etherLightingKitSpec(), client,
	)
}
