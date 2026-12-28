package unifi

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
	resource_ospf_router "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_ospf_router"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// The unifi_ospf_router descriptor is derived from the controller's OSPFRouter
// definition. The scalars are emitted into ospf_router_descriptor_gen.go, as
// are the areas and interfaces element models. The hand judgment kept here is
// the two list_nested objects' encode/decode, which the emitter leaves to the
// descriptor.
//
// areas, areas[].network_ids and router_id are required on create; that
// requiredness comes from behavior.json's writes.OSPFRouter, not from a hand
// decision. areas and router_id are forced required by the compiler (top-level
// wires); areas[].network_ids is declared required in the policy and
// cross-checked against the artifact, the treatment firewall_policy's
// source.zone_id relies on. The v2 OSPF endpoint validates a create for real,
// which is why network_ids carries KeepZero: an empty list is a value the
// controller must see, not an absence.

// ospfElideEmptyString maps a wire "" to null, the nested-member counterpart
// of a top-level StringField's NullZero: an optional member the practitioner
// never wrote comes back as null rather than a configured empty.
func ospfElideEmptyString(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// ospfInt64 reads a numeric interface member. The SDK carries these as
// pointers, so an absent member reads as null and a zero stays 0: priority 0
// (never the designated router) is a value a practitioner configures.
func ospfInt64(p *int64) types.Int64 {
	return types.Int64PointerValue(p)
}

// ospfAreaToAPI encodes one areas element.
func ospfAreaToAPI(ctx context.Context, object types.Object) (ui.OSPFRouterAreas, diag.Diagnostics) {
	var diags diag.Diagnostics
	var m ospfRouterAreasModel
	diags.Append(object.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return ui.OSPFRouterAreas{}, diags
	}
	out := ui.OSPFRouterAreas{
		AreaID:   m.AreaID.ValueString(),
		AreaType: m.AreaType.ValueString(),
		Name:     m.Name.ValueString(),
	}
	if !m.NetworkIDs.IsNull() && !m.NetworkIDs.IsUnknown() {
		diags.Append(m.NetworkIDs.ElementsAs(ctx, &out.NetworkIDs, false)...)
	}
	return out, diags
}

// ospfAreaFromAPI decodes one areas element. network_ids is Required, so it
// comes back as a list value (empty when the controller sends none) rather
// than null.
func ospfAreaFromAPI(ctx context.Context, e ui.OSPFRouterAreas) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	networkIDs, d := types.ListValueFrom(ctx, types.StringType, e.NetworkIDs)
	diags.Append(d...)
	object, d := types.ObjectValue(ospfRouterAreasAttrTypes, map[string]attr.Value{
		"area_id":     ospfElideEmptyString(e.AreaID),
		"area_type":   ospfElideEmptyString(e.AreaType),
		"name":        ospfElideEmptyString(e.Name),
		"network_ids": networkIDs,
	})
	diags.Append(d...)
	return object, diags
}

// ospfInterfaceToAPI encodes one interfaces element. The whole interfaces
// list is written on every update that carries it, so every member goes out.
// The Computed-only authentication keys plan unknown and encode as nothing
// here; ospfCarryInterfaceKeys fills them from the stored interface serving
// the same network before the write.
func ospfInterfaceToAPI(ctx context.Context, object types.Object) (ui.OSPFRouterInterfaces, diag.Diagnostics) {
	var diags diag.Diagnostics
	var m ospfRouterInterfacesModel
	diags.Append(object.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return ui.OSPFRouterInterfaces{}, diags
	}
	out := ui.OSPFRouterInterfaces{
		AuthenticationType:         m.AuthenticationType.ValueString(),
		Cost:                       m.Cost.ValueInt64Pointer(),
		DeadInterval:               m.DeadInterval.ValueInt64Pointer(),
		HelloInterval:              m.HelloInterval.ValueInt64Pointer(),
		NetworkID:                  m.NetworkID.ValueString(),
		PassiveInterface:           m.PassiveInterface.ValueBool(),
		PlainTextAuthenticationKey: m.PlainTextAuthenticationKey.ValueString(),
		Priority:                   m.Priority.ValueInt64Pointer(),
	}
	if !m.Md5AuthenticationKeys.IsNull() && !m.Md5AuthenticationKeys.IsUnknown() {
		var keys []ospfRouterInterfacesMd5AuthenticationKeysModel
		diags.Append(m.Md5AuthenticationKeys.ElementsAs(ctx, &keys, false)...)
		for _, key := range keys {
			out.Md5AuthenticationKeys = append(out.Md5AuthenticationKeys, ui.OSPFRouterMd5AuthenticationKeys{
				ID:  key.ID.ValueInt64Pointer(),
				Key: key.Key.ValueString(),
			})
		}
	}
	return out, diags
}

// ospfInterfaceFromAPI decodes one interfaces element. passive_interface is a
// concrete bool both ways: it carries a schema default, so a false is a value
// rather than an absence. An interface with no MD5 keys reads them as null,
// as the wire's omitempty leaves them out.
func ospfInterfaceFromAPI(ctx context.Context, e ui.OSPFRouterInterfaces) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	keys := types.ListNull(types.ObjectType{AttrTypes: ospfRouterInterfacesMd5AuthenticationKeysAttrTypes})
	if len(e.Md5AuthenticationKeys) > 0 {
		models := make([]ospfRouterInterfacesMd5AuthenticationKeysModel, 0, len(e.Md5AuthenticationKeys))
		for _, key := range e.Md5AuthenticationKeys {
			models = append(models, ospfRouterInterfacesMd5AuthenticationKeysModel{
				ID:  ospfInt64(key.ID),
				Key: ospfElideEmptyString(key.Key),
			})
		}
		var d diag.Diagnostics
		keys, d = types.ListValueFrom(ctx,
			types.ObjectType{AttrTypes: ospfRouterInterfacesMd5AuthenticationKeysAttrTypes}, models)
		diags.Append(d...)
	}
	object, d := types.ObjectValue(ospfRouterInterfacesAttrTypes, map[string]attr.Value{
		"authentication_type":           ospfElideEmptyString(e.AuthenticationType),
		"cost":                          ospfInt64(e.Cost),
		"dead_interval":                 ospfInt64(e.DeadInterval),
		"hello_interval":                ospfInt64(e.HelloInterval),
		"md5_authentication_keys":       keys,
		"network_id":                    ospfElideEmptyString(e.NetworkID),
		"passive_interface":             types.BoolValue(e.PassiveInterface),
		"plain_text_authentication_key": ospfElideEmptyString(e.PlainTextAuthenticationKey),
		"priority":                      ospfInt64(e.Priority),
	})
	diags.Append(d...)
	return object, diags
}

// ospfCarryInterfaceKeys sends each interface's stored authentication keys
// back with it. The keys are Computed-only, and the interfaces list is
// written whole, so a write that left them out would clear keys set in the
// controller's UI. Terraform pairs list elements with prior state by
// position, which would move keys between interfaces when the list is
// reordered, so the keys plan unknown and are matched here by network_id,
// the key the list is documented by. An interface whose network had no
// stored interface carries nothing; one whose plan already holds a value
// keeps it.
func ospfCarryInterfaceKeys(
	ctx context.Context,
	_, effective *ospfRouterKitModel,
	prior ospfRouterKitModel,
	sdk *ui.OSPFRouter,
	_ any,
) diag.Diagnostics {
	var diags diag.Diagnostics
	if len(sdk.Interfaces) == 0 || prior.Interfaces.IsNull() || prior.Interfaces.IsUnknown() ||
		effective.Interfaces.IsNull() || effective.Interfaces.IsUnknown() {
		return diags
	}
	var stored, planned []ospfRouterInterfacesModel
	diags.Append(prior.Interfaces.ElementsAs(ctx, &stored, false)...)
	diags.Append(effective.Interfaces.ElementsAs(ctx, &planned, false)...)
	if diags.HasError() || len(planned) != len(sdk.Interfaces) {
		return diags
	}
	byNetwork := make(map[string]ospfRouterInterfacesModel, len(stored))
	for _, element := range stored {
		if network := element.NetworkID.ValueString(); network != "" {
			byNetwork[network] = element
		}
	}
	for i := range sdk.Interfaces {
		match, ok := byNetwork[sdk.Interfaces[i].NetworkID]
		if !ok || sdk.Interfaces[i].NetworkID == "" {
			continue
		}
		if ospfUnset(planned[i].PlainTextAuthenticationKey) {
			sdk.Interfaces[i].PlainTextAuthenticationKey = match.PlainTextAuthenticationKey.ValueString()
		}
		if ospfUnset(planned[i].Md5AuthenticationKeys) && !match.Md5AuthenticationKeys.IsNull() &&
			!match.Md5AuthenticationKeys.IsUnknown() {
			var keys []ospfRouterInterfacesMd5AuthenticationKeysModel
			diags.Append(match.Md5AuthenticationKeys.ElementsAs(ctx, &keys, false)...)
			sdk.Interfaces[i].Md5AuthenticationKeys = nil
			for _, key := range keys {
				sdk.Interfaces[i].Md5AuthenticationKeys = append(sdk.Interfaces[i].Md5AuthenticationKeys,
					ui.OSPFRouterMd5AuthenticationKeys{ID: key.ID.ValueInt64Pointer(), Key: key.Key.ValueString()})
			}
		}
	}
	return diags
}

// ospfUnset reports whether a planned value carries nothing to send.
func ospfUnset(value attr.Value) bool {
	return value.IsNull() || value.IsUnknown()
}

func ospfRouterKitSpec() resourcekit.Spec[ospfRouterKitModel, ui.OSPFRouter] {
	return resourcekit.Spec[ospfRouterKitModel, ui.OSPFRouter]{
		TypeName:   "ospf_router",
		Subject:    "OSPF Router",
		IDWire:     "_id",
		New:        func() *ui.OSPFRouter { return &ui.OSPFRouter{} },
		ID:         func(m *ospfRouterKitModel) *types.String { return &m.ID },
		Site:       func(m *ospfRouterKitModel) *types.String { return &m.Site },
		Timeouts:   func(m *ospfRouterKitModel) *timeouts.Value { return &m.Timeouts },
		BeforeSend: ospfCarryInterfaceKeys,
		ElementKeys: map[string][]string{
			"interfaces":                         {"network_id"},
			"interfaces.md5_authentication_keys": {"id"},
		},
		Fields: resourcekit.Override(ospfRouterGenFields(), []resourcekit.Field[ospfRouterKitModel, ui.OSPFRouter]{
			resourcekit.ObjectListField[ospfRouterKitModel, ui.OSPFRouter, ui.OSPFRouterAreas]{
				Wire:      "areas",
				Model:     func(m *ospfRouterKitModel) *types.List { return &m.Areas },
				SDK:       func(s *ui.OSPFRouter) *[]ui.OSPFRouterAreas { return &s.Areas },
				AttrTypes: ospfRouterAreasAttrTypes,
				Encode:    ospfAreaToAPI,
				Decode:    ospfAreaFromAPI,
				Elide:     resourcekit.KeepZero,
			},
			resourcekit.ObjectListField[ospfRouterKitModel, ui.OSPFRouter, ui.OSPFRouterInterfaces]{
				Wire:      "interfaces",
				Model:     func(m *ospfRouterKitModel) *types.List { return &m.Interfaces },
				SDK:       func(s *ui.OSPFRouter) *[]ui.OSPFRouterInterfaces { return &s.Interfaces },
				AttrTypes: ospfRouterInterfacesAttrTypes,
				Encode:    ospfInterfaceToAPI,
				Decode:    ospfInterfaceFromAPI,
				Elide:     resourcekit.NullZero,
			},
		}),
		// Seeded here as well as in ospfRouterKitBackend, because Configure
		// binds the real Backend and a unit test calling ToModel on an
		// unconfigured spec still needs the identity accessors.
		Backend: resourcekit.Backend[ui.OSPFRouter]{
			GetID: func(s *ui.OSPFRouter) string { return s.ID },
			SetID: func(s *ui.OSPFRouter, id string) { s.ID = id },
		},
	}
}

func ospfRouterKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_ospf_router.OspfRouterResourceSchema,
		// v1: interfaces[].cost, dead_interval, hello_interval and priority
		// changed from String to Int64, following go-unifi v1.117: the
		// controller stores and sends them as numbers.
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
						ospfUpgradeInterfaceNumbersV0,
					)
					if err != nil {
						resp.Diagnostics.AddError("Failed to upgrade OSPF router state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}},
			}
		},
	}
}

// ospfUpgradeInterfaceNumbersV0 parses each interface's v0 string-typed
// numbers. A value that isn't a base-10 integer -- including "" and null --
// becomes null: v1 can't hold it, and the next plan shows the configured
// value against null rather than failing the upgrade.
func ospfUpgradeInterfaceNumbersV0(state map[string]any) {
	interfaces, ok := state["interfaces"].([]any)
	if !ok {
		return
	}
	for _, element := range interfaces {
		object, ok := element.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"cost", "dead_interval", "hello_interval", "priority"} {
			value, present := object[key]
			if !present {
				continue
			}
			text, _ := value.(string)
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				object[key] = nil
				continue
			}
			object[key] = json.Number(strconv.FormatInt(n, 10))
		}
	}
}

// ospfRouterKitBackend binds the spec to a client. The OSPF endpoints live
// under v2/api, like firewall_policy's.
func ospfRouterKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.OSPFRouter] {
	return resourcekit.Backend[ui.OSPFRouter]{
		Create: func(ctx context.Context, site string, in *ui.OSPFRouter) (*ui.OSPFRouter, error) {
			return client.CreateOSPFRouter(ctx, site, in)
		},
		Read: func(ctx context.Context, site, id string) (*ui.OSPFRouter, error) {
			return client.GetOSPFRouter(ctx, site, id)
		},
		UpdateFields: func(
			ctx context.Context, site string, in *ui.OSPFRouter, fields ...string,
		) (*ui.OSPFRouter, error) {
			return client.UpdateOSPFRouterFields(ctx, site, in, fields...)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteOSPFRouter(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.OSPFRouter, error) {
			return client.ListOSPFRouter(ctx, site)
		},
		GetID: func(s *ui.OSPFRouter) string { return s.ID },
		SetID: func(s *ui.OSPFRouter, id string) { s.ID = id },
	}
}
