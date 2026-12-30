package unifi

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	resource_power_supervisor "oddparts.dev/terraform-provider-unifi/internal/generated/resource_power_supervisor"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// powerSourceAttrTypes is the object schema of a resolved upstream power source.
func powerSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"client_psu_index":   types.Int64Type,
		"power_source_index": types.Int64Type,
		"power_source_mac":   types.StringType,
		"power_source_type":  types.StringType,
	}
}

func powerSupervisorKitSpec() resourcekit.Spec[powerSupervisorKitModel, ui.PowerSupervisor] {
	return resourcekit.Spec[powerSupervisorKitModel, ui.PowerSupervisor]{
		TypeName: "power_supervisor",
		Subject:  "Power Supervisor",
		IDWire:   "id",
		New:      func() *ui.PowerSupervisor { return &ui.PowerSupervisor{} },
		ID:       func(m *powerSupervisorKitModel) *types.String { return &m.ID },
		Site:     func(m *powerSupervisorKitModel) *types.String { return &m.Site },
		Timeouts: func(m *powerSupervisorKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(powerSupervisorGenFields(), []resourcekit.Field[powerSupervisorKitModel, ui.PowerSupervisor]{
			resourcekit.Patched(resourcekit.StringLikeField[powerSupervisorKitModel, ui.PowerSupervisor, hwtypes.MACAddress]{
				Wire:  "client_mac",
				Model: func(m *powerSupervisorKitModel) *hwtypes.MACAddress { return &m.DeviceMAC },
				SDK:   func(s *ui.PowerSupervisor) **string { return &s.ClientMAC },
				New: func(v basetypes.StringValue) hwtypes.MACAddress {
					return hwtypes.MACAddress{StringValue: v}
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.PowerSupervisorPatch) *ui.Opt[string] { return &p.ClientMAC }),
			// The SDK types the durations and consecutive_failures as int, which
			// no field kind carries, and the durations live in one document.
			resourcekit.CustomField[powerSupervisorKitModel, ui.PowerSupervisor, ui.PowerSupervisorPatch]{
				Wires: []string{"settings"},
				Write: powerSupervisorWriteSettings,
				Read: func(
					_ context.Context, sdk *ui.PowerSupervisor,
					_ resourcekit.Received[powerSupervisorKitModel], model *powerSupervisorKitModel,
				) diag.Diagnostics {
					model.HeartbeatInterval = util.DurationValue(int64(util.OrZero(sdk.Settings.HeartbeatInterval)), time.Second)
					model.SilenceThreshold = util.DurationValue(int64(util.OrZero(sdk.Settings.SilenceThreshold)), time.Second)
					model.PowerOffDuration = util.DurationValue(int64(util.OrZero(sdk.Settings.PowerOffDuration)), time.Second)
					model.ConsecutiveFailures = types.Int64Value(int64(util.OrZero(sdk.ConsecutiveFailures)))
					return nil
				},
			},
			// The controller resolves the upstream PoE source itself, so the
			// resource never writes it.
			resourcekit.ReadOnly[powerSupervisorKitModel, ui.PowerSupervisor](
				resourcekit.ObjectListField[powerSupervisorKitModel, ui.PowerSupervisor, ui.PowerSupervisorSource]{
					Wire:      "power_sources",
					Model:     func(m *powerSupervisorKitModel) *types.List { return &m.PowerSources },
					SDK:       func(s *ui.PowerSupervisor) *[]ui.PowerSupervisorSource { return &s.PowerSources },
					AttrTypes: powerSourceAttrTypes(),
					Decode: func(_ context.Context, src ui.PowerSupervisorSource) (types.Object, diag.Diagnostics) {
						return types.ObjectValue(powerSourceAttrTypes(), map[string]attr.Value{
							"client_psu_index":   types.Int64Value(int64(util.OrZero(src.ClientPsuIndex))),
							"power_source_index": types.Int64Value(int64(util.OrZero(src.PowerSourceIndex))),
							"power_source_mac":   types.StringValue(util.OrZero(src.PowerSourceMAC)),
							"power_source_type":  types.StringValue(util.OrZero(src.PowerSourceType)),
						})
					},
					Elide: resourcekit.KeepZero,
				}),
		}),
		MappedElsewhere: []string{
			"settings.heartbeat_interval",
			"settings.power_off_duration",
			"settings.silence_threshold",
			"consecutive_failures",
		},
		// Seeded here as well as in powerSupervisorKitBackend, because
		// Configure binds the real Backend and a unit test calling ToModel on
		// an unconfigured spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.PowerSupervisor]{
			GetID: func(s *ui.PowerSupervisor) string { return s.ID },
		},
		Patch: powerSupervisorPatchBackend(nil),
	}
}

func powerSupervisorWriteSettings(
	_ context.Context, c resourcekit.Change[powerSupervisorKitModel], p *ui.PowerSupervisorPatch,
) diag.Diagnostics {
	var settings ui.PowerSupervisorSettingsPatch
	seconds := func(to *ui.Opt[int], duration func(*powerSupervisorKitModel) timetypes.GoDuration) {
		if c.Prior == nil || !duration(c.Next).Equal(duration(c.Prior)) {
			*to = ui.Set(int(util.DurationUnits(duration(c.Next), time.Second)))
		}
	}
	seconds(&settings.HeartbeatInterval, func(m *powerSupervisorKitModel) timetypes.GoDuration { return m.HeartbeatInterval })
	seconds(&settings.SilenceThreshold, func(m *powerSupervisorKitModel) timetypes.GoDuration { return m.SilenceThreshold })
	seconds(&settings.PowerOffDuration, func(m *powerSupervisorKitModel) timetypes.GoDuration { return m.PowerOffDuration })
	if settings != (ui.PowerSupervisorSettingsPatch{}) {
		p.Settings = ui.Set(settings)
	}
	return nil
}

func powerSupervisorKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_power_supervisor.PowerSupervisorResourceSchema,
		// v1: the three settings durations changed from Int64 seconds to
		// GoDuration strings.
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
						func(state map[string]any) {
							util.SetDurationField(state, "heartbeat_interval", time.Second)
							util.SetDurationField(state, "silence_threshold", time.Second)
							util.SetDurationField(state, "power_off_duration", time.Second)
						},
					)
					if err != nil {
						resp.Diagnostics.AddError(
							"Failed to upgrade power supervisor state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}},
			}
		},
		IdentityVersion: 3,
	}
}

func powerSupervisorKitList() resourcekit.ListSpec[ui.PowerSupervisor] {
	return resourcekit.ListSpec[ui.PowerSupervisor]{
		ConfigSchema: resourcekit.ListSchema("power supervisors", []string{"device_mac"}),
		DisplayName: func(s *ui.PowerSupervisor) string {
			if util.OrZero(s.ClientMAC) != "" {
				return util.OrZero(s.ClientMAC)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.PowerSupervisor) string{
			"device_mac": func(s *ui.PowerSupervisor) string { return util.OrZero(s.ClientMAC) },
		},
	}
}

func powerSupervisorKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.PowerSupervisor] {
	return resourcekit.Backend[ui.PowerSupervisor]{
		Read: func(ctx context.Context, site, id string) (*ui.PowerSupervisor, error) {
			return client.GetPowerSupervisor(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeletePowerSupervisor(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.PowerSupervisor, error) {
			return client.ListPowerSupervisors(ctx, site)
		},
		GetID: func(s *ui.PowerSupervisor) string { return s.ID },
	}
}

func powerSupervisorPatchBackend(client *ui.ApiClient) resourcekit.Patcher[powerSupervisorKitModel, ui.PowerSupervisor] {
	return resourcekit.PatchBackend[powerSupervisorKitModel, ui.PowerSupervisor, ui.PowerSupervisorPatch]{
		Create: resourcekit.CreateFrom[powerSupervisorKitModel, ui.PowerSupervisor, ui.PowerSupervisorPatch](client.CreatePowerSupervisor),
		Patch:  client.PatchPowerSupervisor,
	}
}
