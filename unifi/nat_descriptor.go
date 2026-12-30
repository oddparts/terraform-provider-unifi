package unifi

import (
	"cmp"
	"context"
	"encoding/json"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	resource_nat "oddparts.dev/terraform-provider-unifi/internal/generated/resource_nat"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// The unifi_nat descriptor is derived from the controller's Nat definition.
// Everything mechanical -- the model, and the plain string/bool/int fields --
// is emitted into nat_descriptor_gen.go. The judgment kept by hand here is:
//
//   - source_filter and destination_filter are one shared shape (natFilterModel)
//     over two distinct SDK structs, so they carry hand encode/decode.
//   - exclude, is_predefined and pppoe_use_base_interface are
//     controller-managed (schema-computed); ReadOnly keeps them off the wire.
//   - rule_index is Optional+Computed and must not send an Unknown as 0 (0 is
//     a real index); when unset, natAllocatingCreate may choose one.
//
// protocol, source_filter and destination_filter are required on create; that
// requiredness is not declared here but forced by the compiler from the
// behaviour artifact's writes.Nat.required_on_create, cross-checked against the
// SDK struct.
//
// in_interface suppresses an empty write -- the behaviour artifact records it
// as EMPTY-REJECTED with OMIT-CLEARS, so a rule without one must omit rather
// than send "". The compiler reads that from the artifact and the descriptor
// emitter writes the WriteWhen into nat_descriptor_gen.go.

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
		AddressMatchingType: util.StringValueOrNull(&values.AddressMatchingType),
		FilterType:          types.StringValue(values.FilterType),
		FirewallGroupIDs:    groups,
		InvertAddress:       types.BoolValue(values.InvertAddress),
		InvertPort:          types.BoolValue(values.InvertPort),
		NetworkConfID:       types.StringValue(values.NetworkConfID),
		Port:                util.StringValueOrNull(&values.Port),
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
			// controller internals: read-only, so never sent.
			resourcekit.ReadOnly[natKitModel, ui.Nat](
				resourcekit.BoolField[natKitModel, ui.Nat]{
					Wire:  "exclude",
					Model: func(m *natKitModel) *types.Bool { return &m.Exclude },
					SDK:   func(s *ui.Nat) **bool { return &s.Exclude },
				},
			),
			resourcekit.ReadOnly[natKitModel, ui.Nat](
				resourcekit.BoolField[natKitModel, ui.Nat]{
					Wire:  "is_predefined",
					Model: func(m *natKitModel) *types.Bool { return &m.IsPredefined },
					SDK:   func(s *ui.Nat) **bool { return &s.IsPredefined },
				},
			),
			resourcekit.ReadOnly[natKitModel, ui.Nat](
				resourcekit.BoolField[natKitModel, ui.Nat]{
					Wire:  "pppoe_use_base_interface",
					Model: func(m *natKitModel) *types.Bool { return &m.PppoeUseBaseInterface },
					SDK:   func(s *ui.Nat) **bool { return &s.PppoeUseBaseInterface },
				},
			),
			// The controller never assigns rule_index, yet treats a missing
			// one as a value in its duplicate check, so it is the
			// practitioner's (or natAllocatingCreate's) to send.
			resourcekit.Patched(resourcekit.Int64PtrField[natKitModel, ui.Nat]{
				Wire:        "rule_index",
				Model:       func(m *natKitModel) *types.Int64 { return &m.RuleIndex },
				SDK:         func(s *ui.Nat) **int64 { return &s.RuleIndex },
				Elide:       resourcekit.KeepZero,
				OmitUnknown: true,
			}, func(p *ui.NatPatch) *ui.Opt[int64] { return &p.RuleIndex }),
			// A masquerade rule has no use for an address, so a configured one
			// is not sent and only state holds it. "" is refused everywhere.
			resourcekit.Extend(resourcekit.Patched(resourcekit.StringField[natKitModel, ui.Nat]{
				Wire:      "ip_address",
				Model:     func(m *natKitModel) *types.String { return &m.IPAddress },
				SDK:       func(s *ui.Nat) **string { return &s.IPAddress },
				Elide:     resourcekit.KeepZero,
				WriteWhen: func(m *natKitModel) bool { return m.Type.ValueString() != "MASQUERADE" },
			}, func(p *ui.NatPatch) *ui.Opt[string] { return &p.IPAddress }, resourcekit.ClearDelete),
				nil, natKeepUnsentAddress),
			resourcekit.PatchedAs(resourcekit.ObjectField[natKitModel, ui.Nat, ui.NatSourceFilter]{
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
						Address:             new(v.Address),
						AddressMatchingType: new(v.AddressMatchingType),
						FilterType:          new(v.FilterType),
						FirewallGroupIDs:    v.FirewallGroupIDs,
						InvertAddress:       new(v.InvertAddress),
						InvertPort:          new(v.InvertPort),
						NetworkConfID:       new(v.NetworkConfID),
						Port:                new(v.Port),
					}, diags
				},
				Decode: func(ctx context.Context, sdk *ui.NatSourceFilter) (types.Object, diag.Diagnostics) {
					return natFilterObjectFrom(ctx, natFilterValues{
						Address:             util.OrZero(sdk.Address),
						AddressMatchingType: util.OrZero(sdk.AddressMatchingType),
						FilterType:          util.OrZero(sdk.FilterType),
						FirewallGroupIDs:    sdk.FirewallGroupIDs,
						InvertAddress:       util.OrZero(sdk.InvertAddress),
						InvertPort:          util.OrZero(sdk.InvertPort),
						NetworkConfID:       util.OrZero(sdk.NetworkConfID),
						Port:                util.OrZero(sdk.Port),
					})
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.NatPatch) *ui.Opt[ui.NatSourceFilterPatch] { return &p.SourceFilter },
				func(f ui.NatSourceFilter) ui.NatSourceFilterPatch {
					return ui.NatSourceFilterPatch{
						Address:             setOrDelete(util.OrZero(f.Address)),
						AddressMatchingType: setOrDelete(util.OrZero(f.AddressMatchingType)),
						FilterType:          setOrDelete(util.OrZero(f.FilterType)),
						FirewallGroupIDs:    setOrDeleteSlice(f.FirewallGroupIDs),
						InvertAddress:       ui.Set(util.OrZero(f.InvertAddress)),
						InvertPort:          ui.Set(util.OrZero(f.InvertPort)),
						NetworkConfID:       setOrDelete(util.OrZero(f.NetworkConfID)),
						Port:                setOrDelete(util.OrZero(f.Port)),
					}
				}),
			resourcekit.PatchedAs(resourcekit.ObjectField[natKitModel, ui.Nat, ui.NatDestinationFilter]{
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
						Address:             new(v.Address),
						AddressMatchingType: new(v.AddressMatchingType),
						FilterType:          new(v.FilterType),
						FirewallGroupIDs:    v.FirewallGroupIDs,
						InvertAddress:       new(v.InvertAddress),
						InvertPort:          new(v.InvertPort),
						NetworkConfID:       new(v.NetworkConfID),
						Port:                new(v.Port),
					}, diags
				},
				Decode: func(ctx context.Context, sdk *ui.NatDestinationFilter) (types.Object, diag.Diagnostics) {
					return natFilterObjectFrom(ctx, natFilterValues{
						Address:             util.OrZero(sdk.Address),
						AddressMatchingType: util.OrZero(sdk.AddressMatchingType),
						FilterType:          util.OrZero(sdk.FilterType),
						FirewallGroupIDs:    sdk.FirewallGroupIDs,
						InvertAddress:       util.OrZero(sdk.InvertAddress),
						InvertPort:          util.OrZero(sdk.InvertPort),
						NetworkConfID:       util.OrZero(sdk.NetworkConfID),
						Port:                util.OrZero(sdk.Port),
					})
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.NatPatch) *ui.Opt[ui.NatDestinationFilterPatch] { return &p.DestinationFilter },
				func(f ui.NatDestinationFilter) ui.NatDestinationFilterPatch {
					return ui.NatDestinationFilterPatch{
						Address:             setOrDelete(util.OrZero(f.Address)),
						AddressMatchingType: setOrDelete(util.OrZero(f.AddressMatchingType)),
						FilterType:          setOrDelete(util.OrZero(f.FilterType)),
						FirewallGroupIDs:    setOrDeleteSlice(f.FirewallGroupIDs),
						InvertAddress:       ui.Set(util.OrZero(f.InvertAddress)),
						InvertPort:          ui.Set(util.OrZero(f.InvertPort)),
						NetworkConfID:       setOrDelete(util.OrZero(f.NetworkConfID)),
						Port:                setOrDelete(util.OrZero(f.Port)),
					}
				}),
		}),
		Patch: natPatchBackend(nil, nil),
		// Seeded here as well as in natKitBackend, because Configure binds the
		// real Backend and a unit test calling ToModel on an unconfigured spec
		// would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.Nat]{
			GetID: func(s *ui.Nat) string { return s.ID },
		},
	}
}

func natKeepUnsentAddress(
	_ context.Context, sdk *ui.Nat, in resourcekit.Received[natKitModel], model *natKitModel,
) diag.Diagnostics {
	if util.OrZero(sdk.Type) == "MASQUERADE" && in.Known.IPAddress.ValueString() != "" {
		model.IPAddress = in.Known.IPAddress
	}
	return nil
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
		IdentityVersion: 2,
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

func natKitList() resourcekit.ListSpec[ui.Nat] {
	return resourcekit.ListSpec[ui.Nat]{
		ConfigSchema: resourcekit.ListSchema("NAT rules", []string{"description", "type", "enabled"}),
		DisplayName: func(s *ui.Nat) string {
			return cmp.Or(util.OrZero(s.Description), s.ID)
		},
		Filters: map[string]func(*ui.Nat) string{
			"description": func(s *ui.Nat) string { return util.OrZero(s.Description) },
			"type":        func(s *ui.Nat) string { return util.OrZero(s.Type) },
			"enabled":     func(s *ui.Nat) string { return strconv.FormatBool(util.OrZero(s.Enabled)) },
		},
	}
}

func natKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Nat] {
	return resourcekit.Backend[ui.Nat]{
		Read: func(ctx context.Context, site, id string) (*ui.Nat, error) {
			return client.GetNat(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteNat(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.Nat, error) {
			return client.ListNat(ctx, site)
		},
		GetID: func(s *ui.Nat) string { return s.ID },
	}
}

func natCreate(client *ui.ApiClient) func(context.Context, string, *ui.Nat) (*ui.Nat, error) {
	return func(ctx context.Context, site string, in *ui.Nat) (*ui.Nat, error) {
		created, err := client.CreateNat(ctx, site, in)
		return created, natDuplicateIndexError(err, site, in.RuleIndex)
	}
}

func natPatchBackend(
	client *ui.ApiClient, create func(context.Context, string, *ui.Nat) (*ui.Nat, error),
) resourcekit.Patcher[natKitModel, ui.Nat] {
	return resourcekit.PatchBackend[natKitModel, ui.Nat, ui.NatPatch]{
		Create: resourcekit.CreateFrom[natKitModel, ui.Nat, ui.NatPatch](create),
		Patch: func(ctx context.Context, site, id string, p *ui.NatPatch) (*ui.Nat, error) {
			updated, err := client.PatchNat(ctx, site, id, p)
			var sent *int64
			if index, ok := p.RuleIndex.Get(); ok {
				sent = &index
			}
			return updated, natDuplicateIndexError(err, site, sent)
		},
		Complete: func(_ context.Context, _, _ string, c resourcekit.Change[natKitModel], p *ui.NatPatch) error {
			if c.Next.Type.ValueString() == "MASQUERADE" {
				p.IPAddress = ui.Delete[string]()
			}
			return nil
		},
	}
}
