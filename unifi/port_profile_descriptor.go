package unifi

// port_profile's tagged VLAN membership translation (inclusion list <->
// mode + exclusion list) lives in port_profile_resource.go;
// portProfileVLANField wires it up.

import (
	"context"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	resource_port_profile "oddparts.dev/terraform-provider-unifi/internal/generated/resource_port_profile"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

type ppModel = portProfileKitModel

type ppSDK = ui.PortProfile

type ppPatch = ui.PortProfilePatch

func ppString(
	wire string,
	model func(*ppModel) *types.String,
	sdk func(*ppSDK) **string,
	elide resourcekit.ElideZero,
) resourcekit.StringField[ppModel, ppSDK] {
	return resourcekit.StringField[ppModel, ppSDK]{Wire: wire, Model: model, SDK: sdk, Elide: elide}
}

func portProfileKitSpec() resourcekit.Spec[ppModel, ppSDK] {
	return resourcekit.Spec[ppModel, ppSDK]{
		TypeName: "port_profile",
		Subject:  "Port Profile",
		New:      func() *ppSDK { return &ppSDK{} },
		ID:       func(m *ppModel) *types.String { return &m.ID },
		Site:     func(m *ppModel) *types.String { return &m.Site },
		Timeouts: func(m *ppModel) *timeouts.Value { return &m.Timeouts },
		Patch:    portProfilePatchBackend(nil),
		// Prefetch is bound in Configure, where the client exists.

		Fields: resourcekit.Override(portProfileGenFields(), []resourcekit.Field[portProfileKitModel, ppSDK]{
			// "force_authorized" on an empty read.
			resourcekit.Patched(resourcekit.StringField[ppModel, ppSDK]{
				Wire:        "dot1x_ctrl",
				Model:       func(m *ppModel) *types.String { return &m.Dot1xCtrl },
				SDK:         func(s *ppSDK) **string { return &s.Dot1XCtrl },
				ReadDefault: "force_authorized",
			}, func(p *ppPatch) *ui.Opt[string] { return &p.Dot1XCtrl }),
			// The controller takes a profile that leaves autoneg out as undecided,
			// so an absent one is not read as false.
			resourcekit.Patched(resourcekit.BoolPtrField[ppModel, ppSDK]{
				Wire:  "autoneg",
				Model: func(m *ppModel) *types.Bool { return &m.Autoneg },
				SDK:   func(s *ppSDK) **bool { return &s.Autoneg },
			}, func(p *ppPatch) *ui.Opt[bool] { return &p.Autoneg }),
			resourcekit.Patched(resourcekit.DurationPtrField[ppModel, ppSDK]{
				Wire:  "dot1x_idle_timeout",
				Model: func(m *ppModel) *timetypes.GoDuration { return &m.Dot1xIdleTimeout },
				SDK:   func(s *ppSDK) **int64 { return &s.Dot1XIDleTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			}, func(p *ppPatch) *ui.Opt[int64] { return &p.Dot1XIDleTimeout }),
			// "native" on an empty read; portProfileVLANField overrides it whenever
			// a VLAN mode is derived.
			resourcekit.Patched(resourcekit.StringField[ppModel, ppSDK]{
				Wire:        "forward",
				Model:       func(m *ppModel) *types.String { return &m.Forward },
				SDK:         func(s *ppSDK) **string { return &s.Forward },
				ReadDefault: "native",
			}, func(p *ppPatch) *ui.Opt[string] { return &p.Forward }),
			// "switch" on an empty read.
			resourcekit.Patched(resourcekit.StringField[ppModel, ppSDK]{
				Wire:        "op_mode",
				Model:       func(m *ppModel) *types.String { return &m.OpMode },
				SDK:         func(s *ppSDK) **string { return &s.OpMode },
				ReadDefault: "switch",
			}, func(p *ppPatch) *ui.Opt[string] { return &p.OpMode }),
			resourcekit.Patched(ppString(
				"tagged_vlan_mgmt",
				func(m *ppModel) *types.String { return &m.TaggedVLANMgmt },
				func(s *ppSDK) **string { return &s.TaggedVLANMgmt },
				resourcekit.NullZero,
			), func(p *ppPatch) *ui.Opt[string] { return &p.TaggedVLANMgmt }),
			portProfileVLANField(),
			resourcekit.Extend(resourcekit.Patched(resourcekit.BoolField[ppModel, ppSDK]{
				Wire:  "lldpmed_notify_enabled",
				Model: func(m *ppModel) *types.Bool { return &m.LldpmedNotifyEnabled },
				SDK:   func(s *ppSDK) **bool { return &s.LldpmedNotifyEnabled },
			}, func(p *ppPatch) *ui.Opt[bool] { return &p.LldpmedNotifyEnabled }, resourcekit.ClearZero),
				nil, portProfileReadNotify),
			portProfileStormField("stormctrl_bcast_level", "rate",
				func(m *ppModel) *types.Int64 { return &m.StormctrlBcastLevel },
				func(m *ppModel) *types.Int64 { return &m.StormctrlBcastRate },
				func(s *ppSDK) **int64 { return &s.StormctrlBroadcastastLevel },
				func(p *ppPatch) *ui.Opt[int64] { return &p.StormctrlBroadcastastLevel }),
			portProfileStormField("stormctrl_bcast_rate", "level",
				func(m *ppModel) *types.Int64 { return &m.StormctrlBcastRate },
				func(m *ppModel) *types.Int64 { return &m.StormctrlBcastLevel },
				func(s *ppSDK) **int64 { return &s.StormctrlBroadcastastRate },
				func(p *ppPatch) *ui.Opt[int64] { return &p.StormctrlBroadcastastRate }),
			portProfileStormField("stormctrl_mcast_level", "rate",
				func(m *ppModel) *types.Int64 { return &m.StormctrlMcastLevel },
				func(m *ppModel) *types.Int64 { return &m.StormctrlMcastRate },
				func(s *ppSDK) **int64 { return &s.StormctrlMcastLevel },
				func(p *ppPatch) *ui.Opt[int64] { return &p.StormctrlMcastLevel }),
			portProfileStormField("stormctrl_mcast_rate", "level",
				func(m *ppModel) *types.Int64 { return &m.StormctrlMcastRate },
				func(m *ppModel) *types.Int64 { return &m.StormctrlMcastLevel },
				func(s *ppSDK) **int64 { return &s.StormctrlMcastRate },
				func(p *ppPatch) *ui.Opt[int64] { return &p.StormctrlMcastRate }),
			portProfileStormField("stormctrl_ucast_level", "rate",
				func(m *ppModel) *types.Int64 { return &m.StormctrlUcastLevel },
				func(m *ppModel) *types.Int64 { return &m.StormctrlUcastRate },
				func(s *ppSDK) **int64 { return &s.StormctrlUcastLevel },
				func(p *ppPatch) *ui.Opt[int64] { return &p.StormctrlUcastLevel }),
			portProfileStormField("stormctrl_ucast_rate", "level",
				func(m *ppModel) *types.Int64 { return &m.StormctrlUcastRate },
				func(m *ppModel) *types.Int64 { return &m.StormctrlUcastLevel },
				func(s *ppSDK) **int64 { return &s.StormctrlUcastRate },
				func(p *ppPatch) *ui.Opt[int64] { return &p.StormctrlUcastRate }),
		}),
		// Seeded here as well as in portProfileKitBackend, because Configure binds
		// the real Backend and a unit test calling ToModel on an unconfigured
		// spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ppSDK]{
			GetID: func(s *ppSDK) string { return s.ID },
		},
	}
}

func portProfileKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_port_profile.PortProfileResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         3,
		IdentityVersion: 3,
		Rewrite:         communityPortProfile,
	}
}

func portProfileKitList() resourcekit.ListSpec[ppSDK] {
	return resourcekit.ListSpec[ppSDK]{
		ConfigSchema: resourcekit.ListSchema("port profiles", []string{"name"}),
		DisplayName: func(s *ppSDK) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ppSDK) string{
			"name": func(s *ppSDK) string { return util.OrZero(s.Name) },
		},
	}
}

func portProfileKitBackend(client *ui.ApiClient) resourcekit.Backend[ppSDK] {
	return resourcekit.Backend[ppSDK]{
		Read: func(ctx context.Context, site, id string) (*ppSDK, error) {
			return client.GetPortProfile(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeletePortProfile(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ppSDK, error) {
			return client.ListPortProfile(ctx, site)
		},
		GetID: func(s *ppSDK) string { return s.ID },
	}
}

func portProfilePatchBackend(client *ui.ApiClient) resourcekit.Patcher[ppModel, ppSDK] {
	return resourcekit.PatchBackend[ppModel, ppSDK, ppPatch]{
		Create: resourcekit.CreateFrom[ppModel, ppSDK, ppPatch](client.CreatePortProfile),
		Patch:  client.PatchPortProfile,
	}
}

// portProfileVLANField writes the exclusion list, and the mode and forward it
// implies, from the VLAN settings the practitioner wrote, and reads back the
// two attributes that show that list.
func portProfileVLANField() resourcekit.CustomField[ppModel, ppSDK, ppPatch] {
	return resourcekit.CustomField[ppModel, ppSDK, ppPatch]{
		Wires: []string{"excluded_networkconf_ids"},
		Write: func(ctx context.Context, c resourcekit.Change[ppModel], p *ppPatch) diag.Diagnostics {
			// Reads config, not plan: judging plan values (which Terraform fills from
			// prior state) would reject a configuration the practitioner never actually wrote.
			config, diags := portProfileVLANConfigFromModel(ctx, c.Config)
			if diags.HasError() {
				return diags
			}
			if c.Prior != nil && portProfileVLANUnchanged(c.Next, c.Prior) {
				return diags
			}
			networks, _ := c.Prefetched.([]ui.Network)
			universe := portProfileTaggedNetworkUniverse(networks, c.Next.NativeNetworkconfID.ValueString())
			if err := applyPortProfileVLANConfig(config, universe, p); err != nil {
				diags.AddError("Invalid tagged network selection", resourcekit.DiagErrorText(err))
			}
			// Exclusions the configuration does not mention stay as they are.
			if !config.TaggedConfigured && !config.ExcludedConfigured && config.Mode == "custom" &&
				c.Prior != nil && c.Prior.TaggedVLANMgmt.ValueString() == "custom" {
				p.ExcludedNetworkIDs = ui.OptSlice[string]{}
			}
			return diags
		},
		Read: func(ctx context.Context, sdk *ppSDK, in resourcekit.Received[ppModel], model *ppModel) diag.Diagnostics {
			networks, _ := in.Prefetched.([]ui.Network)
			diags := setPortProfileTaggedNetworkState(ctx, sdk, networks, model)
			// The exclusions mean something only under the custom mode.
			model.ExcludedNetworkconfIDs = types.SetNull(types.StringType)
			if util.OrZero(sdk.TaggedVLANMgmt) == "custom" {
				excluded, d := types.SetValueFrom(ctx, types.StringType, uniqueStrings(sdk.ExcludedNetworkIDs))
				diags.Append(d...)
				model.ExcludedNetworkconfIDs = excluded
			}
			return diags
		},
	}
}

func uniqueStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	slices.Sort(out)
	return slices.Compact(out)
}

func portProfileVLANUnchanged(next, prior *ppModel) bool {
	return next.TaggedNetworkconfIDs.Equal(prior.TaggedNetworkconfIDs) &&
		next.ExcludedNetworkconfIDs.Equal(prior.ExcludedNetworkconfIDs) &&
		next.TaggedVLANMgmt.Equal(prior.TaggedVLANMgmt) &&
		next.Forward.Equal(prior.Forward) &&
		next.NativeNetworkconfID.Equal(prior.NativeNetworkconfID)
}

// portProfileReadNotify reads an off lldpmed_notify_enabled as unset when
// nothing was known: the controller reports false for a profile without one.
func portProfileReadNotify(
	_ context.Context, sdk *ppSDK, in resourcekit.Received[ppModel], model *ppModel,
) diag.Diagnostics {
	if in.Known.LldpmedNotifyEnabled.IsNull() && !util.OrZero(sdk.LldpmedNotifyEnabled) {
		model.LldpmedNotifyEnabled = types.BoolNull()
	}
	return nil
}

// portProfileStormField is one storm control threshold. The controller keeps a
// level and a rate side by side and uses the one stormctrl_type names, so the
// unused one is neither cleared nor read.
func portProfileStormField(
	wire, otherType string,
	model, other func(*ppModel) *types.Int64,
	sdk func(*ppSDK) **int64,
	patch func(*ppPatch) *ui.Opt[int64],
) resourcekit.PatchField[ppModel, ppSDK, ppPatch] {
	return resourcekit.Extend(
		resourcekit.Patched(resourcekit.Int64PtrField[ppModel, ppSDK]{
			Wire: wire, Model: model, SDK: sdk, Elide: resourcekit.NullZero,
		}, patch, resourcekit.ClearZero),
		func(_ context.Context, c resourcekit.Change[ppModel], p *ppPatch) diag.Diagnostics {
			if model(c.Plan).IsNull() && (!other(c.Plan).IsNull() || c.Plan.StormctrlType.ValueString() == otherType) {
				*patch(p) = ui.Opt[int64]{}
			}
			return nil
		},
		func(_ context.Context, sdk *ppSDK, in resourcekit.Received[ppModel], m *ppModel) diag.Diagnostics {
			if model(&in.Known).IsNull() && (!other(&in.Known).IsNull() || util.OrZero(sdk.StormctrlType) == otherType) {
				*model(m) = types.Int64Null()
			}
			return nil
		},
	)
}
