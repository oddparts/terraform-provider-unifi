package unifi

// The mgmt section descriptor: unifi_setting's spike surface for
// resourcekit.SpecSection, replacing the hand-written writeMgmtSection /
// readMgmtSection (setting_sections.go) and their mgmtModelToSetting /
// mgmtSettingToModel mappers (deleted from setting_resource.go). The model
// types and attribute-type maps moved here too, from setting_resource.go:
// descriptor_mapping_test.go's loadDescriptors reads a descriptor's model
// tags from the same file the Spec literal is in.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// mgmtKitSpec maps every attribute of the generated mgmt schema
// (resource_setting/setting_resource_gen.go's "mgmt" SingleNestedAttribute)
// onto settings.Mgmt. Elide judgments follow resourcekit.ElideProblems'
// schema-driven rule, not a transcription of the old mgmtSettingToModel:
// every attribute here is Optional+Computed with no validator rejecting an
// empty value, so KeepZero is what the check demands for all but
// ssh_password (Optional, not Computed -- NullZero), ssh_username (an
// SDK-derived RegexMatches now rejects "" -- NullZero) and the eight plain
// bools (BoolField carries no Elide at all). ssh_username's flip is a real
// behaviour change: mgmtAfterReceive only nulls it when the prior is null
// or unknown (unconfigured); for a configured prior it leaves the model
// value untouched, so a configured ssh_username whose controller read
// comes back "" now surfaces as null rather than "". The plan-conditioned
// nulls mgmtSettingToModel applied on top of that live in mgmtAfterReceive
// instead, attribute by attribute -- see its own comment.
func mgmtKitSpec() resourcekit.Spec[settingMgmtModel, settings.Mgmt] {
	return resourcekit.Spec[settingMgmtModel, settings.Mgmt]{
		TypeName: "setting_mgmt",
		Subject:  "Mgmt Setting",
		New:      func() *settings.Mgmt { return &settings.Mgmt{} },
		Fields: resourcekit.Override(settingMgmtGenFields(), []resourcekit.Field[settingMgmtModel, settings.Mgmt]{
			resourcekit.PatchedSlice(resourcekit.ObjectListField[settingMgmtModel, settings.Mgmt, settings.SettingMgmtSSHKeys]{
				Wire:      "x_ssh_keys",
				Model:     func(m *settingMgmtModel) *types.List { return &m.SSHKeys },
				SDK:       func(s *settings.Mgmt) *[]settings.SettingMgmtSSHKeys { return &s.SSHKeys },
				AttrTypes: mgmtSshKeysAttrTypes,
				Encode:    mgmtSSHKeyEncode,
				Decode:    mgmtSSHKeyDecode,
				// The controller assigns these; mgmtPatcher sends back what it holds.
				Unmodelled: []string{"date", "fingerprint"},
				Elide:      resourcekit.KeepZero,
			}, func(p *settings.MgmtPatch) *ui.OptSlice[settings.SettingMgmtSSHKeys] { return &p.SSHKeys }),
		}),
		Patch: mgmtPatcher(nil),
	}
}

func mgmtSSHKeyEncode(
	ctx context.Context, object types.Object,
) (settings.SettingMgmtSSHKeys, diag.Diagnostics) {
	var model mgmtSshKeysModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return settings.SettingMgmtSSHKeys{
		Name:    new(model.Name.ValueString()),
		KeyType: new(model.Type.ValueString()),
		Key:     new(model.Key.ValueString()),
		Comment: new(model.Comment.ValueString()),
	}, diags
}

func mgmtSSHKeyDecode(
	ctx context.Context, element settings.SettingMgmtSSHKeys,
) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, mgmtSshKeysAttrTypes, mgmtSshKeysModel{
		Name:    types.StringValue(util.OrZero(element.Name)),
		Type:    types.StringValue(util.OrZero(element.KeyType)),
		Key:     types.StringValue(util.OrZero(element.Key)),
		Comment: types.StringValue(util.OrZero(element.Comment)),
	})
}

// mgmtAfterReceive reproduces today's mgmtSettingToModel: every mgmt
// attribute is plan-conditioned -- null unless the practitioner's own
// config (prior) set it, so an unmanaged mgmt attribute never drifts.
// ssh_password is never read from the wire at all (the controller returns
// only a hash); ssh_keys additionally nulls a configured-but-empty read,
// matching mgmtSettingToModel's own nested else-branch.
func mgmtAfterReceive(
	_ context.Context, sdk *settings.Mgmt, model *settingMgmtModel, prior settingMgmtModel,
) diag.Diagnostics {
	// A view-only login is shown none of the SSH members, and the SDK decodes
	// that as false and "". An administrator's answer carries x_mgmt_key.
	if util.OrZero(sdk.MgmtKey) == "" && !util.OrZero(sdk.SSHEnabled) && !util.OrZero(sdk.SSHAuthPasswordEnabled) && util.OrZero(sdk.SSHUsername) == "" {
		model.SSHEnabled = prior.SSHEnabled
		model.SSHAuthPasswordEnabled = prior.SSHAuthPasswordEnabled
		model.SSHUsername = prior.SSHUsername
	}
	boolOrNull := func(priorValue, modelValue types.Bool) types.Bool {
		if priorValue.IsNull() || priorValue.IsUnknown() {
			return types.BoolNull()
		}
		return modelValue
	}
	model.AutoUpgrade = boolOrNull(prior.AutoUpgrade, model.AutoUpgrade)
	model.SSHEnabled = boolOrNull(prior.SSHEnabled, model.SSHEnabled)
	model.AdvancedFeatureEnabled = boolOrNull(prior.AdvancedFeatureEnabled, model.AdvancedFeatureEnabled)
	model.DebugToolsEnabled = boolOrNull(prior.DebugToolsEnabled, model.DebugToolsEnabled)
	model.DirectConnectEnabled = boolOrNull(prior.DirectConnectEnabled, model.DirectConnectEnabled)
	model.UnifiIdpEnabled = boolOrNull(prior.UnifiIdpEnabled, model.UnifiIdpEnabled)
	model.WifimanEnabled = boolOrNull(prior.WifimanEnabled, model.WifimanEnabled)
	model.SSHAuthPasswordEnabled = boolOrNull(prior.SSHAuthPasswordEnabled, model.SSHAuthPasswordEnabled)

	if prior.AutoUpgradeHour.IsNull() || prior.AutoUpgradeHour.IsUnknown() {
		model.AutoUpgradeHour = types.Int64Null()
	}
	if prior.SSHUsername.IsNull() || prior.SSHUsername.IsUnknown() {
		model.SSHUsername = types.StringNull()
	}

	// The controller never echoes plaintext (only a hash), so the read
	// always restores whatever the plan/prior held -- configured or not.
	model.SSHPassword = prior.SSHPassword

	sshKeysType := types.ObjectType{AttrTypes: mgmtSshKeysAttrTypes}
	switch {
	case prior.SSHKeys.IsNull() || prior.SSHKeys.IsUnknown():
		model.SSHKeys = types.ListNull(sshKeysType)
	case len(model.SSHKeys.Elements()) == 0:
		model.SSHKeys = types.ListNull(sshKeysType)
	}

	return nil
}

// mgmtPatcher carries over what is stored on an SSH key beyond the managed
// members, its date and fingerprint included.
func mgmtPatcher(client *ui.ApiClient) resourcekit.Patcher[settingMgmtModel, settings.Mgmt] {
	return keepingPatcher[settingMgmtModel, settings.Mgmt, settings.MgmtPatch](client, "x_ssh_keys",
		func(sent, stored any) {
			keys, _ := sent.([]any)
			held, _ := stored.([]any)
			for _, key := range keys {
				for _, old := range held {
					if sameSSHKey(key, old) {
						keepStored(key, old, "name", "type", "key", "comment")
						break
					}
				}
			}
		})
}

// sameSSHKey reports whether two entries are one key, whatever their comment.
func sameSSHKey(a, b any) bool {
	x, ok := a.(map[string]any)
	y, ok2 := b.(map[string]any)
	return ok && ok2 && x["name"] == y["name"] && x["type"] == y["type"] && x["key"] == y["key"]
}

// mgmtKitBackend reads the section; the Spec's Patch writes it.
func mgmtKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.Mgmt] {
	return resourcekit.Backend[settings.Mgmt]{
		Read: func(ctx context.Context, site, _ string) (*settings.Mgmt, error) {
			_, mgmt, err := ui.GetSetting[*settings.Mgmt](client, ctx, site)
			if err != nil {
				return nil, err
			}
			return mgmt, nil
		},
	}
}

// mgmtKitSection builds the mgmt entry for settingResource's Sections, bound
// to client via settingKitSections, which calls it with r.client.ApiClient.
func mgmtKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := mgmtKitSpec()
	spec.Backend = mgmtKitBackend(client)
	spec.Patch = mgmtPatcher(client)
	return resourcekit.SpecSection[settingResourceModel, settingMgmtModel, settings.Mgmt]{
		SectionName:  "mgmt",
		Get:          func(m *settingResourceModel) *types.Object { return &m.Mgmt },
		Set:          func(m *settingResourceModel, o types.Object) { m.Mgmt = o },
		AttrTypes:    mgmtAttrTypes,
		Spec:         spec,
		AfterReceive: mgmtAfterReceive,
	}
}
