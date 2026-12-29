package unifi

// The igmp_snooping section maps all fifteen of settings.IgmpSnooping's
// fields. Fourteen are generated; querier_addresses is a list of objects, so
// it is laid over them here as an ObjectListField, the same kind
// global_switch's acl_l3_isolation uses.
//
// Every attribute is Optional+Computed without UseStateForUnknown. That is
// what keeps an omitted attribute off the wire: UseStateForUnknown would
// copy the prior state into the plan, the mask is built from what the plan
// carries, and the masked write would then re-send every stored querier and
// flood option on each update. Left unknown, an omitted attribute never
// joins the mask, and the read that follows every write fills it from the
// controller. TestIgmpSnoopingOmittedQuerierFieldsStayOffTheWire pins this.
//
// Controller fact, not a provider behaviour (measured on 10.4.57): enabled only
// sticks when network_ids names at least one network. A plan that sets
// enabled=true with an empty network_ids reads back false. This descriptor
// sends exactly what the plan configures either way; the controller's own
// conditional acceptance is exercised by TestAccSettingResource_igmpSnooping,
// not asserted here.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// igmpSnoopingNoPrimaryQuerier is the code a controller answers an enabling
// write with when querier_mode is left at PRIMARY_AND_FAILOVER, its default,
// and no primary querier is named. Measured on a UniFi Network 11 controller;
// querier_mode OFF is accepted there.
const igmpSnoopingNoPrimaryQuerier = "api.err.PrimaryAndFailoverRequiresPrimaryQuerierCandidate"

func igmpSnoopingKitSpec() resourcekit.Spec[settingIgmpSnoopingModel, settings.IgmpSnooping] {
	return resourcekit.Spec[settingIgmpSnoopingModel, settings.IgmpSnooping]{
		TypeName: "setting_igmp_snooping",
		Subject:  "IGMP Snooping Setting",
		New:      func() *settings.IgmpSnooping { return &settings.IgmpSnooping{} },
		Fields: resourcekit.Override(settingIgmpSnoopingGenFields(), []resourcekit.Field[settingIgmpSnoopingModel, settings.IgmpSnooping]{
			resourcekit.PatchedSlice(resourcekit.ObjectListField[
				settingIgmpSnoopingModel, settings.IgmpSnooping, settings.SettingIgmpSnoopingQuerierAddresses,
			]{
				Wire:  "querier_addresses",
				Model: func(m *settingIgmpSnoopingModel) *types.List { return &m.QuerierAddresses },
				SDK: func(s *settings.IgmpSnooping) *[]settings.SettingIgmpSnoopingQuerierAddresses {
					return &s.QuerierAddresses
				},
				AttrTypes: igmpSnoopingQuerierAddressesAttrTypes,
				Encode:    igmpSnoopingQuerierAddressesEncode,
				Decode:    igmpSnoopingQuerierAddressesDecode,
				Elide:     resourcekit.KeepZero,
			}, func(p *settings.IgmpSnoopingPatch) *ui.OptSlice[settings.SettingIgmpSnoopingQuerierAddresses] {
				return &p.QuerierAddresses
			}),
		}),
		Patch: settingPatcher[settingIgmpSnoopingModel, settings.IgmpSnooping, settings.IgmpSnoopingPatch](nil),
	}
}

func igmpSnoopingQuerierAddressesEncode(
	ctx context.Context, object types.Object,
) (settings.SettingIgmpSnoopingQuerierAddresses, diag.Diagnostics) {
	var model igmpSnoopingQuerierAddressesModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return settings.SettingIgmpSnoopingQuerierAddresses{
		MAC:            model.MAC.ValueString(),
		NetworkID:      model.NetworkID.ValueString(),
		QuerierAddress: model.QuerierAddress.ValueString(),
		QueryInterval:  model.QueryInterval.ValueInt64Pointer(),
	}, diags
}

func igmpSnoopingQuerierAddressesDecode(
	ctx context.Context, element settings.SettingIgmpSnoopingQuerierAddresses,
) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, igmpSnoopingQuerierAddressesAttrTypes, igmpSnoopingQuerierAddressesModel{
		MAC:            types.StringValue(element.MAC),
		NetworkID:      types.StringValue(element.NetworkID),
		QuerierAddress: types.StringValue(element.QuerierAddress),
		QueryInterval:  types.Int64PointerValue(element.QueryInterval),
	})
}

// igmpSnoopingKitBackend binds igmpSnoopingKitSpec to a client: Read is
// GetSetting[*settings.IgmpSnooping], UpdateFields is the masked
// UpdateSettingFields -- naming only the fields the plan set.
func igmpSnoopingKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.IgmpSnooping] {
	return resourcekit.Backend[settings.IgmpSnooping]{
		Read: func(ctx context.Context, site, _ string) (*settings.IgmpSnooping, error) {
			_, doc, err := ui.GetSetting[*settings.IgmpSnooping](client, ctx, site)
			if err != nil {
				return nil, err
			}
			return doc, nil
		},
	}
}

// igmpSnoopingWriteError says what to change when the controller refuses
// PRIMARY_AND_FAILOVER without a primary querier. The refusal arrives even
// when the plan never mentions the querier, because the mode is the
// controller's stored default, so the bare code alone does not point at the
// fix.
func igmpSnoopingWriteError(err error) error {
	var apiErr *ui.APIError
	if !errors.As(err, &apiErr) ||
		(!strings.Contains(apiErr.Message, igmpSnoopingNoPrimaryQuerier) && apiErr.RC != igmpSnoopingNoPrimaryQuerier) {
		return err
	}
	return fmt.Errorf(
		"the controller requires a primary querier while querier_mode is PRIMARY_AND_FAILOVER, "+
			"which is its default: set igmp_snooping.primary_querier, or set "+
			"igmp_snooping.querier_mode = \"OFF\": %w", err)
}

// igmpSnoopingKitSection builds the igmp_snooping entry for settingResource's
// Sections, bound to client via settingKitSections.
func igmpSnoopingKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := igmpSnoopingKitSpec()
	spec.Backend = igmpSnoopingKitBackend(client)
	spec.Patch = settingPatcher[settingIgmpSnoopingModel, settings.IgmpSnooping, settings.IgmpSnoopingPatch](client, igmpSnoopingWriteError)
	return resourcekit.SpecSection[settingResourceModel, settingIgmpSnoopingModel, settings.IgmpSnooping]{
		SectionName: "igmp_snooping",
		Get:         func(m *settingResourceModel) *types.Object { return &m.IgmpSnooping },
		Set:         func(m *settingResourceModel, o types.Object) { m.IgmpSnooping = o },
		AttrTypes:   igmpSnoopingAttrTypes,
		Spec:        spec,
	}
}
