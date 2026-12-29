package unifi

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_nat "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_nat"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// The unifi_nat descriptor is derived from the controller's Nat definition.
// Everything mechanical -- the model, and the plain string/bool/int fields --
// is emitted into nat_descriptor_gen.go. The judgment kept by hand here is:
//
//   - source_filter and destination_filter are one shared shape (natFilterModel)
//     over two distinct SDK structs, so they carry hand encode/decode.
//   - exclude, is_predefined and pppoe_use_base_interface are
//     controller-managed (schema-computed); ReadOnly keeps them off the write
//     mask, though a create's full-struct write still carries them.
//   - rule_index is Optional+Computed and must not send an Unknown as 0 (0 is
//     a real index); when unset, natAllocatingCreate may choose one.
//
// protocol, source_filter and destination_filter are required on create; that
// requiredness is not declared here but forced by the compiler from the
// behaviour artifact's writes.Nat.required_on_create, cross-checked against the
// SDK struct.
//
// in_interface and ip_address suppress an empty write -- the behaviour
// artifact records both as EMPTY-REJECTED with OMIT-CLEARS, so a rule that
// carries neither must omit rather than send "". That WriteWhen is no longer
// hand-authored here: the compiler reads the artifact's empty family and the
// descriptor emitter emits it into nat_descriptor_gen.go.

// natFilterValues is the member set both SDK filter types share, converted
// separately since Go cannot reach a struct field generically.
type natFilterValues struct {
	Address             string
	AddressMatchingType string
	FilterType          string
	FirewallGroupIDs    []string
	InvertAddress       bool
	InvertPort          bool
	NetworkConfID       string
	Port                string
}

// natFilterValuesFrom reads a filter object. firewall_group_ids is guarded
// against null/unknown, which is what a create leaves it as before the
// controller answers.
func natFilterValuesFrom(ctx context.Context, object types.Object) (natFilterValues, diag.Diagnostics) {
	var diags diag.Diagnostics
	var m natFilterModel
	diags.Append(object.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return natFilterValues{}, diags
	}
	values := natFilterValues{
		Address:             m.Address.ValueString(),
		AddressMatchingType: m.AddressMatchingType.ValueString(),
		FilterType:          m.FilterType.ValueString(),
		InvertAddress:       m.InvertAddress.ValueBool(),
		InvertPort:          m.InvertPort.ValueBool(),
		NetworkConfID:       m.NetworkConfID.ValueString(),
		Port:                m.Port.ValueString(),
	}
	if !m.FirewallGroupIDs.IsNull() && !m.FirewallGroupIDs.IsUnknown() {
		diags.Append(m.FirewallGroupIDs.ElementsAs(ctx, &values.FirewallGroupIDs, false)...)
	}
	return values, diags
}

func natFilterObjectFrom(ctx context.Context, values natFilterValues) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	groups, d := types.ListValueFrom(ctx, types.StringType, values.FirewallGroupIDs)
	diags.Append(d...)
	object, d := types.ObjectValueFrom(ctx, natFilterModel{}.AttributeTypes(), natFilterModel{
		Address:             types.StringValue(values.Address),
		AddressMatchingType: util.StringValueOrNull(values.AddressMatchingType),
		FilterType:          types.StringValue(values.FilterType),
		FirewallGroupIDs:    groups,
		InvertAddress:       types.BoolValue(values.InvertAddress),
		InvertPort:          types.BoolValue(values.InvertPort),
		NetworkConfID:       types.StringValue(values.NetworkConfID),
		Port:                util.StringValueOrNull(values.Port),
	})
	diags.Append(d...)
	return object, diags
}

func natKitSpec() resourcekit.Spec[natKitModel, ui.Nat] {
	return resourcekit.Spec[natKitModel, ui.Nat]{
		TypeName: "nat",
		Subject:  "NAT Rule",
		IDWire:   "_id",
		New:      func() *ui.Nat { return &ui.Nat{} },
		ID:       func(m *natKitModel) *types.String { return &m.ID },
		Site:     func(m *natKitModel) *types.String { return &m.Site },
		Timeouts: func(m *natKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(natGenFields(), []resourcekit.Field[natKitModel, ui.Nat]{
			// exclude, is_predefined and pppoe_use_base_interface are
			// controller internals: read-only, so they never join the write
			// mask; a create's full-struct write still sends them as false,
			// which is the value the controller assigns anyway.
			resourcekit.ReadOnly[natKitModel, ui.Nat](
				resourcekit.BoolField[natKitModel, ui.Nat]{
					Wire:  "exclude",
					Model: func(m *natKitModel) *types.Bool { return &m.Exclude },
					SDK:   func(s *ui.Nat) *bool { return &s.Exclude },
				},
			),
			resourcekit.ReadOnly[natKitModel, ui.Nat](
				resourcekit.BoolField[natKitModel, ui.Nat]{
					Wire:  "is_predefined",
					Model: func(m *natKitModel) *types.Bool { return &m.IsPredefined },
					SDK:   func(s *ui.Nat) *bool { return &s.IsPredefined },
				},
			),
			resourcekit.ReadOnly[natKitModel, ui.Nat](
				resourcekit.BoolField[natKitModel, ui.Nat]{
					Wire:  "pppoe_use_base_interface",
					Model: func(m *natKitModel) *types.Bool { return &m.PppoeUseBaseInterface },
					SDK:   func(s *ui.Nat) *bool { return &s.PppoeUseBaseInterface },
				},
			),
			// The controller never assigns rule_index, yet treats a missing
			// one as a value in its duplicate check, so it is the
			// practitioner's (or natAllocatingCreate's) to send.
			resourcekit.Int64PtrField[natKitModel, ui.Nat]{
				Wire:        "rule_index",
				Model:       func(m *natKitModel) *types.Int64 { return &m.RuleIndex },
				SDK:         func(s *ui.Nat) **int64 { return &s.RuleIndex },
				Elide:       resourcekit.KeepZero,
				OmitUnknown: true,
			},
			resourcekit.ObjectField[natKitModel, ui.Nat, ui.NatSourceFilter]{
				Wire:      "source_filter",
				Model:     func(m *natKitModel) *types.Object { return &m.SourceFilter },
				SDK:       func(s *ui.Nat) **ui.NatSourceFilter { return &s.SourceFilter },
				AttrTypes: natFilterModel{}.AttributeTypes(),
				Encode: func(ctx context.Context, object types.Object) (*ui.NatSourceFilter, diag.Diagnostics) {
					v, diags := natFilterValuesFrom(ctx, object)
					if diags.HasError() {
						return nil, diags
					}
					return &ui.NatSourceFilter{
						Address:             v.Address,
						AddressMatchingType: v.AddressMatchingType,
						FilterType:          v.FilterType,
						FirewallGroupIDs:    v.FirewallGroupIDs,
						InvertAddress:       v.InvertAddress,
						InvertPort:          v.InvertPort,
						NetworkConfID:       v.NetworkConfID,
						Port:                v.Port,
					}, diags
				},
				Decode: func(ctx context.Context, sdk *ui.NatSourceFilter) (types.Object, diag.Diagnostics) {
					return natFilterObjectFrom(ctx, natFilterValues{
						Address:             sdk.Address,
						AddressMatchingType: sdk.AddressMatchingType,
						FilterType:          sdk.FilterType,
						FirewallGroupIDs:    sdk.FirewallGroupIDs,
						InvertAddress:       sdk.InvertAddress,
						InvertPort:          sdk.InvertPort,
						NetworkConfID:       sdk.NetworkConfID,
						Port:                sdk.Port,
					})
				},
				Elide: resourcekit.KeepZero,
			},
			resourcekit.ObjectField[natKitModel, ui.Nat, ui.NatDestinationFilter]{
				Wire:      "destination_filter",
				Model:     func(m *natKitModel) *types.Object { return &m.DestinationFilter },
				SDK:       func(s *ui.Nat) **ui.NatDestinationFilter { return &s.DestinationFilter },
				AttrTypes: natFilterModel{}.AttributeTypes(),
				Encode: func(ctx context.Context, object types.Object) (*ui.NatDestinationFilter, diag.Diagnostics) {
					v, diags := natFilterValuesFrom(ctx, object)
					if diags.HasError() {
						return nil, diags
					}
					return &ui.NatDestinationFilter{
						Address:             v.Address,
						AddressMatchingType: v.AddressMatchingType,
						FilterType:          v.FilterType,
						FirewallGroupIDs:    v.FirewallGroupIDs,
						InvertAddress:       v.InvertAddress,
						InvertPort:          v.InvertPort,
						NetworkConfID:       v.NetworkConfID,
						Port:                v.Port,
					}, diags
				},
				Decode: func(ctx context.Context, sdk *ui.NatDestinationFilter) (types.Object, diag.Diagnostics) {
					return natFilterObjectFrom(ctx, natFilterValues{
						Address:             sdk.Address,
						AddressMatchingType: sdk.AddressMatchingType,
						FilterType:          sdk.FilterType,
						FirewallGroupIDs:    sdk.FirewallGroupIDs,
						InvertAddress:       sdk.InvertAddress,
						InvertPort:          sdk.InvertPort,
						NetworkConfID:       sdk.NetworkConfID,
						Port:                sdk.Port,
					})
				},
				Elide: resourcekit.KeepZero,
			},
		}),
		// Seeded here as well as in natKitBackend, because Configure binds the
		// real Backend and a unit test calling ToModel on an unconfigured spec
		// would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.Nat]{
			GetID: func(s *ui.Nat) string { return s.ID },
			SetID: func(s *ui.Nat, id string) { s.ID = id },
		},
	}
}

func natKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_nat.NatResourceSchema,
		// v1: port, source_filter.port and destination_filter.port changed
		// from Int64 to String, following go-unifi v1.117: the controller
		// stores and sends the port as a string.
		Version:  1,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Upgraders: func(_ context.Context, built schema.Schema) map[int64]resource.StateUpgrader {
			return map[int64]resource.StateUpgrader{
				0: {StateUpgrader: func(
					ctx context.Context,
					req resource.UpgradeStateRequest,
					resp *resource.UpgradeStateResponse,
				) {
					if req.RawState == nil {
						return
					}
					dv, err := util.UpgradeDurationRawState(
						built.Type().TerraformType(ctx),
						req.RawState.JSON,
						natUpgradePortsV0,
					)
					if err != nil {
						resp.Diagnostics.AddError("Failed to upgrade NAT rule state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}},
			}
		},
	}
}

// natUpgradePortsV0 rewrites each v0 port, stored as a number, to its decimal
// string. A null or absent port stays null.
func natUpgradePortsV0(state map[string]any) {
	natNumberToString(state, "port")
	for _, filter := range []string{"source_filter", "destination_filter"} {
		if object, ok := state[filter].(map[string]any); ok {
			natNumberToString(object, "port")
		}
	}
}

func natNumberToString(object map[string]any, key string) {
	number, ok := object[key].(json.Number)
	if !ok {
		return
	}
	if n, err := number.Int64(); err == nil {
		object[key] = strconv.FormatInt(n, 10)
		return
	}
	object[key] = number.String()
}

func natKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Nat] {
	return resourcekit.Backend[ui.Nat]{
		Create: func(ctx context.Context, site string, in *ui.Nat) (*ui.Nat, error) {
			created, err := client.CreateNat(ctx, site, in)
			return created, natDuplicateIndexError(err, site, in.RuleIndex)
		},
		Read: func(ctx context.Context, site, id string) (*ui.Nat, error) {
			return client.GetNat(ctx, site, id)
		},
		UpdateFields: func(
			ctx context.Context, site string, in *ui.Nat, fields ...string,
		) (*ui.Nat, error) {
			updated, err := client.UpdateNatFields(ctx, site, in, fields...)
			return updated, natDuplicateIndexError(err, site, in.RuleIndex)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteNat(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.Nat, error) {
			return client.ListNat(ctx, site)
		},
		GetID: func(s *ui.Nat) string { return s.ID },
		SetID: func(s *ui.Nat, id string) { s.ID = id },
	}
}
