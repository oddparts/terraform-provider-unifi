package unifi

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	resource_device "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_device"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util/retry"
	ui "oddparts.dev/go-unifi/unifi"
)

// configNetworkToObject and configNetworkFromObject are ObjectField's Decode
// and Encode for config_network.
func configNetworkToObject(ctx context.Context, cn *ui.DeviceConfigNetwork) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	if cn == nil || (cn.Type == "" && cn.IP == "" && cn.Gateway == "" && cn.Netmask == "") {
		return types.ObjectNull(configNetworkAttrTypes()), diags
	}

	model := configNetworkModel{
		Type:           util.StringValueOrNull(cn.Type),
		IP:             util.StringValueOrNull(cn.IP),
		Netmask:        util.StringValueOrNull(cn.Netmask),
		Gateway:        util.StringValueOrNull(cn.Gateway),
		DNS1:           util.StringValueOrNull(cn.DNS1),
		DNS2:           util.StringValueOrNull(cn.DNS2),
		DNSsuffix:      util.StringValueOrNull(cn.DNSsuffix),
		BondingEnabled: types.BoolValue(cn.BondingEnabled),
	}

	objVal, objDiags := types.ObjectValueFrom(ctx, configNetworkAttrTypes(), model)
	diags.Append(objDiags...)
	return objVal, diags
}

func configNetworkFromObject(ctx context.Context, object types.Object) (*ui.DeviceConfigNetwork, diag.Diagnostics) {
	var diags diag.Diagnostics

	if object.IsNull() || object.IsUnknown() {
		return nil, diags
	}

	var model configNetworkModel
	diags.Append(object.As(ctx, &model, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	cn := &ui.DeviceConfigNetwork{
		Type:           model.Type.ValueString(),
		IP:             model.IP.ValueString(),
		Netmask:        model.Netmask.ValueString(),
		Gateway:        model.Gateway.ValueString(),
		DNS1:           model.DNS1.ValueString(),
		DNS2:           model.DNS2.ValueString(),
		DNSsuffix:      model.DNSsuffix.ValueString(),
		BondingEnabled: model.BondingEnabled.ValueBool(),
	}

	return cn, diags
}

// deviceKitBackend wires the SDK calls the kit drives.
//
// The writes, and the adoption that stands in for a create, are
// devicePatchBackend's.
func deviceKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Device] {
	return resourcekit.Backend[ui.Device]{
		Read: func(ctx context.Context, site, id string) (*ui.Device, error) {
			return client.GetDevice(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			device, err := client.GetDevice(ctx, site, id)
			if err != nil {
				return err
			}
			return client.ForgetDevice(ctx, site, device.MAC)
		},
		List: func(ctx context.Context, site string) ([]ui.Device, error) {
			return client.ListDevice(ctx, site)
		},
		GetID: func(s *ui.Device) string { return s.ID },
		SetID: func(s *ui.Device, id string) { s.ID = id },
	}
}

// deviceWaitForState polls until the device reaches targetState.
//
// Swallowing NotFound and api.err.UnknownDevice below is required: a forgotten
// device briefly disappears before reappearing, and treating either as fatal
// would fail an adoption that is merely in progress.
func deviceWaitForState(
	ctx context.Context,
	client *ui.ApiClient,
	site, mac string,
	targetState ui.DeviceState,
	pendingStates []ui.DeviceState,
	timeout time.Duration,
) (*ui.Device, error) {
	// Always consider unknown to be a pending state.
	pendingStates = append(pendingStates, ui.DeviceStateUnknown)

	var pending []string
	for _, state := range pendingStates {
		pending = append(pending, state.String())
	}

	wait := retry.StateChangeConf{
		Pending: pending,
		Target:  []string{targetState.String()},
		Refresh: func() (any, string, error) {
			device, err := client.GetDeviceByMAC(ctx, site, mac)

			if _, ok := err.(*ui.NotFoundError); ok {
				err = nil
			}

			if err != nil && strings.Contains(err.Error(), "api.err.UnknownDevice") {
				err = nil
			}

			var state string
			if device != nil {
				state = device.State.String()
			}

			if device == nil {
				return nil, state, err
			}

			return device, state, err
		},
		Timeout:        timeout,
		NotFoundChecks: 30,
	}

	outputRaw, err := wait.WaitForStateContext(ctx)

	if output, ok := outputRaw.(*ui.Device); ok {
		return output, err
	}

	return nil, err
}

// deviceReconcilePortOverrides rebuilds port_override state from the prior
// set, not the controller's answer: it keeps a port unchanged unless the
// practitioner declared it, and for a declared port reconciles every
// modelled member the practitioner set (non-null in prior) to the value the
// controller reported, so drift on any of them surfaces on the next plan.
// op_mode and tagged_networkconf_ids are the two members it handles
// differently -- see the loop body.
func deviceReconcilePortOverrides(
	ctx context.Context,
	prior types.Set,
	apiOverrides []ui.DevicePortOverrides,
) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics

	apiByIndex := make(map[int64]ui.DevicePortOverrides, len(apiOverrides))
	for _, po := range apiOverrides {
		if po.PortIDX != nil {
			apiByIndex[*po.PortIDX] = po
		}
	}

	var priorModels []portOverrideModel
	diags.Append(prior.ElementsAs(ctx, &priorModels, false)...)
	if diags.HasError() {
		return prior, diags
	}

	// One reconcile per Go type, each guarded by the prior being non-null: a
	// member the practitioner never declared stays as it was, so an
	// Optional-only attribute the config left null does not gain a value and
	// diff forever. Reconciling every declared member (not just the six the
	// legacy pass covered) is safe because the capture records nothing
	// discarded on a port-override write (discarded.DevicePortOverrides = []),
	// so the value read back is the value the controller kept and a declared
	// member reading back changed is genuine drift. setting_preference owns no
	// sibling members on a device (ownership.Device is empty), so no member
	// needs a "controller derives this" carve-out.
	reconcileString := func(prior types.String, v string) types.String {
		if prior.IsNull() || !prior.IsUnknown() && prior.ValueString() == v {
			return prior
		}
		if v == "" {
			return types.StringNull()
		}
		return types.StringValue(v)
	}
	reconcileBool := func(prior types.Bool, v bool) types.Bool {
		if prior.IsNull() {
			return prior
		}
		return types.BoolValue(v)
	}
	reconcileInt64 := func(prior types.Int64, v *int64) types.Int64 {
		if prior.IsNull() {
			return prior
		}
		return types.Int64PointerValue(v)
	}
	// The collection helpers assume a non-null prior; the call site guards it.
	// An empty API value yields an empty collection, not null, the way the
	// legacy excluded_networkconf_ids reconcile did. String sets are sorted
	// for a stable result (a set ignores order); lists keep the API's order,
	// since a list is order-sensitive and a reorder is real drift.
	reconcileStringSet := func(v []string) (types.Set, diag.Diagnostics) {
		sorted := append([]string(nil), v...)
		sort.Strings(sorted)
		vals := make([]attr.Value, len(sorted))
		for i, s := range sorted {
			vals[i] = types.StringValue(s)
		}
		return types.SetValue(types.StringType, vals)
	}
	reconcileStringList := func(v []string) (types.List, diag.Diagnostics) {
		vals := make([]attr.Value, len(v))
		for i, s := range v {
			vals[i] = types.StringValue(s)
		}
		return types.ListValue(types.StringType, vals)
	}
	reconcileInt64List := func(v []int64) (types.List, diag.Diagnostics) {
		vals := make([]attr.Value, len(v))
		for i, n := range v {
			vals[i] = types.Int64Value(n)
		}
		return types.ListValue(types.Int64Type, vals)
	}

	elements := make([]attr.Value, 0, len(priorModels))
	for _, pm := range priorModels {
		idx := pm.Index.ValueInt64()
		apiPO, found := apiByIndex[idx]
		if !found {
			// Port not in API response — keep prior value unchanged.
			objVal, objDiags := types.ObjectValueFrom(ctx, pm.AttributeTypes(), pm)
			diags.Append(objDiags...)
			elements = append(elements, objVal)
			continue
		}

		updated := pm

		updated.Name = reconcileString(pm.Name, apiPO.Name)
		updated.PortProfileID = reconcileString(pm.PortProfileID, apiPO.PortProfileID)
		updated.PoeMode = reconcileString(pm.PoeMode, apiPO.PoeMode)
		updated.Dot1xCtrl = reconcileString(pm.Dot1xCtrl, apiPO.Dot1XCtrl)
		updated.FecMode = reconcileString(pm.FecMode, apiPO.FecMode)
		updated.Forward = reconcileString(pm.Forward, apiPO.Forward)
		updated.NativeNetworkID = reconcileString(pm.NativeNetworkID, apiPO.NATiveNetworkID)
		updated.SettingPreference = reconcileString(pm.SettingPreference, apiPO.SettingPreference)
		updated.StormctrlType = reconcileString(pm.StormctrlType, apiPO.StormctrlType)
		updated.TaggedVLANMgmt = reconcileString(pm.TaggedVLANMgmt, apiPO.TaggedVLANMgmt)
		updated.VoiceNetworkID = reconcileString(pm.VoiceNetworkID, apiPO.VoiceNetworkID)

		updated.Autoneg = reconcileBool(pm.Autoneg, apiPO.Autoneg)
		updated.EgressRateLimitKbpsEnabled = reconcileBool(pm.EgressRateLimitKbpsEnabled, apiPO.EgressRateLimitKbpsEnabled)
		updated.FlowControlEnabled = reconcileBool(pm.FlowControlEnabled, apiPO.FlowControlEnabled)
		updated.FullDuplex = reconcileBool(pm.FullDuplex, apiPO.FullDuplex)
		updated.Isolation = reconcileBool(pm.Isolation, apiPO.Isolation)
		updated.LldpmedEnabled = reconcileBool(pm.LldpmedEnabled, apiPO.LldpmedEnabled)
		updated.LldpmedNotifyEnabled = reconcileBool(pm.LldpmedNotifyEnabled, apiPO.LldpmedNotifyEnabled)
		updated.PortKeepaliveEnabled = reconcileBool(pm.PortKeepaliveEnabled, apiPO.PortKeepaliveEnabled)
		updated.PortSecurityEnabled = reconcileBool(pm.PortSecurityEnabled, apiPO.PortSecurityEnabled)
		updated.StormctrlBroadcastEnabled = reconcileBool(pm.StormctrlBroadcastEnabled, apiPO.StormctrlBroadcastastEnabled)
		updated.StormctrlMcastEnabled = reconcileBool(pm.StormctrlMcastEnabled, apiPO.StormctrlMcastEnabled)
		updated.StormctrlUcastEnabled = reconcileBool(pm.StormctrlUcastEnabled, apiPO.StormctrlUcastEnabled)
		updated.StpPortMode = reconcileBool(pm.StpPortMode, apiPO.StpPortMode)

		updated.EgressRateLimitKbps = reconcileInt64(pm.EgressRateLimitKbps, apiPO.EgressRateLimitKbps)
		updated.MirrorPortIDX = reconcileInt64(pm.MirrorPortIDX, apiPO.MirrorPortIDX)
		updated.PriorityQueue1Level = reconcileInt64(pm.PriorityQueue1Level, apiPO.PriorityQueue1Level)
		updated.PriorityQueue2Level = reconcileInt64(pm.PriorityQueue2Level, apiPO.PriorityQueue2Level)
		updated.PriorityQueue3Level = reconcileInt64(pm.PriorityQueue3Level, apiPO.PriorityQueue3Level)
		updated.PriorityQueue4Level = reconcileInt64(pm.PriorityQueue4Level, apiPO.PriorityQueue4Level)
		updated.Speed = reconcileInt64(pm.Speed, apiPO.Speed)
		updated.StormctrlBroadcastLevel = reconcileInt64(pm.StormctrlBroadcastLevel, apiPO.StormctrlBroadcastastLevel)
		updated.StormctrlBroadcastRate = reconcileInt64(pm.StormctrlBroadcastRate, apiPO.StormctrlBroadcastastRate)
		updated.StormctrlMcastLevel = reconcileInt64(pm.StormctrlMcastLevel, apiPO.StormctrlMcastLevel)
		updated.StormctrlMcastRate = reconcileInt64(pm.StormctrlMcastRate, apiPO.StormctrlMcastRate)
		updated.StormctrlUcastLevel = reconcileInt64(pm.StormctrlUcastLevel, apiPO.StormctrlUcastLevel)
		updated.StormctrlUcastRate = reconcileInt64(pm.StormctrlUcastRate, apiPO.StormctrlUcastRate)

		if !pm.Dot1XIDleTimeout.IsNull() {
			updated.Dot1XIDleTimeout = util.DurationPtrValue(apiPO.Dot1XIDleTimeout, time.Second)
		}
		if !pm.ExcludedNetworkIDs.IsNull() {
			set, setDiags := reconcileStringSet(apiPO.ExcludedNetworkIDs)
			diags.Append(setDiags...)
			updated.ExcludedNetworkIDs = set
		}
		if !pm.MulticastRouterNetworkconfIDs.IsNull() {
			set, setDiags := reconcileStringSet(apiPO.MulticastRouterNetworkIDs)
			diags.Append(setDiags...)
			updated.MulticastRouterNetworkconfIDs = set
		}
		if !pm.PortSecurityMACAddress.IsNull() {
			list, listDiags := reconcileStringList(apiPO.PortSecurityMACAddress)
			diags.Append(listDiags...)
			updated.PortSecurityMACAddress = list
		}
		if !pm.AggregateMembers.IsNull() {
			list, listDiags := reconcileInt64List(apiPO.AggregateMembers)
			diags.Append(listDiags...)
			updated.AggregateMembers = list
		}

		// op_mode is computed, so it is read whether or not it is declared. A
		// plain switch port reports none.
		if apiPO.OpMode == "" {
			updated.OpMode = types.StringValue("switch")
		} else {
			updated.OpMode = types.StringValue(apiPO.OpMode)
		}

		// tagged_networkconf_ids stays out of the reconcile: it is
		// declarable-but-inert -- never written, so it has no round-trip.

		objVal, objDiags := types.ObjectValueFrom(ctx, updated.AttributeTypes(), updated)
		diags.Append(objDiags...)
		elements = append(elements, objVal)
	}

	if diags.HasError() {
		return prior, diags
	}

	setValue, setDiags := types.SetValue(
		types.ObjectType{AttrTypes: portOverrideAttrTypes()},
		elements,
	)
	diags.Append(setDiags...)
	if diags.HasError() {
		return prior, diags
	}
	return setValue, diags
}

// devicePortsKey is the private-state key recording that port_override mirrors
// every override the controller holds. An import sets it; an apply whose
// configuration covers less clears it, and from then on state follows only the
// declared ports. State without the key does the same.
const devicePortsKey = "all_ports"

// devicePorts carries that record between the wrappers in
// device_kit_resource.go and deviceReadPorts, through the context.
type devicePorts struct {
	mirror bool // read every override
	whole  bool // set after a write: state holds every override
}

type devicePortsContext struct{}

// deviceMirrorPortOverrides reads every override the controller holds. A
// member stays null while it is zero, because the SDK does not say whether the
// controller reported a zero or nothing; prior keeps the form it had.
func deviceMirrorPortOverrides(
	ctx context.Context, prior types.Set, overrides []ui.DevicePortOverrides,
) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	attrTypes := portOverrideAttrTypes()
	known := map[int64]map[string]attr.Value{}
	for _, element := range prior.Elements() {
		if object, ok := element.(types.Object); ok {
			if index, ok := object.Attributes()["index"].(types.Int64); ok {
				known[index.ValueInt64()] = object.Attributes()
			}
		}
	}
	elements := []attr.Value{}
	for _, override := range overrides {
		if override.PortIDX == nil {
			continue
		}
		// An unknown member counts as declared, so the reconcile reads it.
		was, seed := known[*override.PortIDX], map[string]attr.Value{}
		for name, attrType := range attrTypes {
			unknown, err := attrType.ValueFromTerraform(ctx,
				tftypes.NewValue(attrType.TerraformType(ctx), tftypes.UnknownValue))
			if err != nil {
				diags.AddError("Error Reading Port Overrides", resourcekit.DiagErrorText(err))
				return prior, diags
			}
			seed[name] = unknown
			if value, ok := was[name]; ok && !value.IsNull() {
				seed[name] = value
			}
		}
		seed["index"] = types.Int64Value(*override.PortIDX)
		set, d := types.SetValue(types.ObjectType{AttrTypes: attrTypes},
			[]attr.Value{types.ObjectValueMust(attrTypes, seed)})
		diags.Append(d...)
		read, d := deviceReconcilePortOverrides(ctx, set, []ui.DevicePortOverrides{override})
		diags.Append(d...)
		if diags.HasError() {
			return prior, diags
		}
		object, ok := read.Elements()[0].(types.Object)
		if !ok {
			continue
		}
		members := object.Attributes()
		for name, value := range members {
			if before, ok := was[name]; (!ok || before.IsNull()) && deviceUnreported(value) {
				members[name], _ = attrTypes[name].ValueFromTerraform(ctx,
					tftypes.NewValue(attrTypes[name].TerraformType(ctx), nil))
			}
		}
		elements = append(elements, types.ObjectValueMust(attrTypes, members))
	}
	mirrored, d := types.SetValue(types.ObjectType{AttrTypes: attrTypes}, elements)
	diags.Append(d...)
	return mirrored, diags
}

func deviceUnreported(value attr.Value) bool {
	switch value := value.(type) {
	case types.Bool:
		return !value.ValueBool()
	case types.List:
		return len(value.Elements()) == 0
	case types.Set:
		return len(value.Elements()) == 0
	}
	return value.IsUnknown()
}

// deviceReadPorts rebuilds port_override from what is known. A null one stays
// null, or the next plan would remove ports nobody declared; see devicePortsKey.
func deviceReadPorts(
	ctx context.Context, sdk *ui.Device, _ resourcekit.Received[deviceKitModel], model *deviceKitModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	ports, _ := ctx.Value(devicePortsContext{}).(*devicePorts)
	if ports == nil {
		ports = &devicePorts{}
	}

	// Only an import leaves these null. Neither is on the controller, so
	// they take the schema's defaults.
	if model.AllowAdoption.IsNull() {
		model.AllowAdoption = types.BoolValue(true)
	}
	if model.ForgetOnDestroy.IsNull() {
		model.ForgetOnDestroy = types.BoolValue(true)
	}

	if ports.mirror {
		mirrored, d := deviceMirrorPortOverrides(ctx, model.PortOverride, sdk.PortOverrides)
		diags.Append(d...)
		model.PortOverride = mirrored
	} else if model.PortOverride.IsNull() || model.PortOverride.IsUnknown() {
		// A listed device's zero model carries an untyped null here, which the
		// framework rejects with MISSING TYPE.
		if model.PortOverride.ElementType(ctx) == nil {
			model.PortOverride = types.SetNull(devicePortOverrideElementType(ctx))
		}
	} else {
		reconciled, d := deviceReconcilePortOverrides(ctx, model.PortOverride, sdk.PortOverrides)
		diags.Append(d...)
		if !diags.HasError() {
			model.PortOverride = reconciled
		}
	}
	if mirrored, d := deviceMirrorPortOverrides(ctx, model.PortOverride, sdk.PortOverrides); !d.HasError() {
		ports.whole = mirrored.Equal(model.PortOverride)
	}
	return diags
}

// deviceReadRadios is deviceReadPorts for radio_table. That one is computed, so
// an unconfigured create plans it unknown, and it becomes null here.
func deviceReadRadios(
	ctx context.Context, sdk *ui.Device, _ resourcekit.Received[deviceKitModel], model *deviceKitModel,
) diag.Diagnostics {
	if model.RadioTable.IsNull() || model.RadioTable.IsUnknown() {
		model.RadioTable = types.ListNull(deviceRadioTableElementType(ctx))
		return nil
	}
	reconciled, diags := deviceReconcileRadioTable(ctx, model.RadioTable, sdk.RadioTable)
	if !diags.HasError() {
		model.RadioTable = reconciled
	}
	return diags
}

// deviceReconcileRadioTable rebuilds radio_table state from the prior list, not
// the controller's whole array: it keeps a radio unchanged unless the
// practitioner declared it, and for a declared radio reconciles every modelled
// member the practitioner set (non-null in prior) to the value the controller
// reported, so drift surfaces on the next plan. It is keyed by name, the
// controller's own radio key. It mirrors deviceReconcilePortOverrides, with two
// differences the capture dictates: dfs is read back only to resolve an unset
// Computed value, never over a set one (the controller discards a written dfs,
// so reading it back would diff forever), and there is no whole-collection
// carve-out like op_mode because radio_table carries no such default.
func deviceReconcileRadioTable(
	ctx context.Context,
	prior types.List,
	apiRadios []ui.DeviceRadioTable,
) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics

	apiByName := make(map[string]ui.DeviceRadioTable, len(apiRadios))
	for _, r := range apiRadios {
		if r.Name != "" {
			apiByName[r.Name] = r
		}
	}

	var priorModels []radioTableModel
	diags.Append(prior.ElementsAs(ctx, &priorModels, false)...)
	if diags.HasError() {
		return prior, diags
	}

	// A member the practitioner never declared stays as it was, so an
	// Optional-only value the config left null does not gain one and diff
	// forever. An Optional+Computed member left unset is Unknown rather than
	// null, and reconcileX below reads the controller's value for it (Unknown
	// is not null), which resolves the Computed without inventing drift.
	reconcileString := func(prior types.String, v string) types.String {
		if prior.IsNull() || !prior.IsUnknown() && prior.ValueString() == v {
			return prior
		}
		if v == "" {
			return types.StringNull()
		}
		return types.StringValue(v)
	}
	reconcileBool := func(prior types.Bool, v bool) types.Bool {
		if prior.IsNull() {
			return prior
		}
		return types.BoolValue(v)
	}
	reconcileInt64 := func(prior types.Int64, v *int64) types.Int64 {
		if prior.IsNull() {
			return prior
		}
		return types.Int64PointerValue(v)
	}

	elements := make([]attr.Value, 0, len(priorModels))
	for _, pm := range priorModels {
		name := pm.Name.ValueString()
		apiR, found := apiByName[name]
		if !found {
			// Radio not in the API response -- keep the prior value unchanged.
			objVal, objDiags := types.ObjectValueFrom(ctx, radioTableAttrTypes(), pm)
			diags.Append(objDiags...)
			elements = append(elements, objVal)
			continue
		}

		updated := pm

		updated.Radio = reconcileString(pm.Radio, apiR.Radio)
		updated.Channel = reconcileString(pm.Channel, apiR.Channel)
		updated.TxPower = reconcileString(pm.TxPower, apiR.TxPower)
		updated.TxPowerMode = reconcileString(pm.TxPowerMode, apiR.TxPowerMode)
		updated.Name = reconcileString(pm.Name, apiR.Name)

		updated.MinRssiEnabled = reconcileBool(pm.MinRssiEnabled, apiR.MinRssiEnabled)
		updated.HardNoiseFloorEnabled = reconcileBool(pm.HardNoiseFloorEnabled, apiR.HardNoiseFloorEnabled)
		updated.LoadbalanceEnabled = reconcileBool(pm.LoadbalanceEnabled, apiR.LoadbalanceEnabled)
		updated.SensLevelEnabled = reconcileBool(pm.SensLevelEnabled, apiR.SensLevelEnabled)
		updated.VwireEnabled = reconcileBool(pm.VwireEnabled, apiR.VwireEnabled)

		updated.Ht = reconcileInt64(pm.Ht, apiR.Ht)
		updated.MinRssi = reconcileInt64(pm.MinRssi, apiR.MinRssi)
		updated.AntennaGain = reconcileInt64(pm.AntennaGain, apiR.AntennaGain)
		updated.AntennaID = reconcileInt64(pm.AntennaID, apiR.AntennaID)
		updated.Maxsta = reconcileInt64(pm.Maxsta, apiR.Maxsta)
		updated.SensLevel = reconcileInt64(pm.SensLevel, apiR.SensLevel)

		// dfs is discarded on write (behavior.json), so a value the practitioner
		// set must not be overwritten by the controller's own -- that would diff
		// forever. It is Optional+Computed, though, so an unset one is Unknown
		// and has to resolve to a known value; take the controller's only then.
		if pm.Dfs.IsUnknown() {
			updated.Dfs = types.BoolValue(apiR.Dfs)
		} else {
			updated.Dfs = pm.Dfs
		}

		objVal, objDiags := types.ObjectValueFrom(ctx, radioTableAttrTypes(), updated)
		diags.Append(objDiags...)
		elements = append(elements, objVal)
	}

	if diags.HasError() {
		return prior, diags
	}

	listValue, listDiags := types.ListValue(
		types.ObjectType{AttrTypes: radioTableAttrTypes()},
		elements,
	)
	diags.Append(listDiags...)
	if diags.HasError() {
		return prior, diags
	}
	return listValue, diags
}

// deviceKitSpec is the whole of unifi_device's behaviour.
func deviceKitSpec() resourcekit.Spec[deviceKitModel, ui.Device] {
	return resourcekit.Spec[deviceKitModel, ui.Device]{
		TypeName: "device",
		Subject:  "Device",
		New:      func() *ui.Device { return &ui.Device{} },
		ID:       func(m *deviceKitModel) *types.String { return &m.ID },
		Site:     func(m *deviceKitModel) *types.String { return &m.Site },
		Timeouts: func(m *deviceKitModel) *timeouts.Value { return &m.Timeouts },
		Patch:    devicePatchBackend(nil),
		// Fields is one literal because an instrument parses this file rather
		// than running it; assembling it via helper calls would make every
		// field in it read as missing.
		Fields: resourcekit.Override(deviceGenFields(), []resourcekit.Field[deviceKitModel, ui.Device]{
			resourcekit.Patched(resourcekit.DurationPtrField[deviceKitModel, ui.Device]{
				Wire:  "lcm_idle_timeout",
				Model: func(m *deviceKitModel) *timetypes.GoDuration { return &m.LcmIdleTimeout },
				SDK:   func(s *ui.Device) **int64 { return &s.LcmIDleTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			}, func(p *devicePatch) *ui.Opt[int64] { return &p.LcmIDleTimeout }),
			// New must be set here: ToModel calls it on every read and list, and
			// a nil New panics. ZeroReadProblems guards this by running every
			// field's ToModel against a zero object.
			resourcekit.ReadOnly(resourcekit.StringLikeField[deviceKitModel, ui.Device, hwtypes.MACAddress]{
				Wire:  "mac",
				Model: func(m *deviceKitModel) *hwtypes.MACAddress { return &m.MAC },
				SDK:   func(s *ui.Device) *string { return &s.MAC },
				New: func(v basetypes.StringValue) hwtypes.MACAddress {
					return hwtypes.MACAddress{StringValue: v}
				},
				Elide: resourcekit.NullZero,
			}),
			resourcekit.ReadOnly(resourcekit.Int64Field[deviceKitModel, ui.Device]{
				Wire:  "state",
				Model: func(m *deviceKitModel) *types.Int64 { return &m.State },
				SDK:   func(s *ui.Device) *int64 { return (*int64)(&s.State) },
				Elide: resourcekit.KeepZero,
			}),
			resourcekit.Extend(resourcekit.PatchedSlice(resourcekit.ObjectListField[deviceKitModel, ui.Device, ui.DeviceOutletOverrides]{
				Wire:      "outlet_overrides",
				Model:     func(m *deviceKitModel) *types.List { return &m.OutletOverrides },
				SDK:       func(s *ui.Device) *[]ui.DeviceOutletOverrides { return &s.OutletOverrides },
				AttrTypes: outletOverrideAttrTypes(),
				Encode:    deviceOutletFromObject,
				Decode:    deviceOutletToObject,
				Elide:     resourcekit.KeepZero,
			}, func(p *devicePatch) *ui.OptSlice[ui.DeviceOutletOverrides] { return &p.OutletOverrides }),
				deviceWriteOutlets, nil),
			resourcekit.Patched(resourcekit.ObjectField[deviceKitModel, ui.Device, ui.DeviceConfigNetwork]{
				Wire:      "config_network",
				Model:     func(m *deviceKitModel) *types.Object { return &m.ConfigNetwork },
				SDK:       func(s *ui.Device) **ui.DeviceConfigNetwork { return &s.ConfigNetwork },
				AttrTypes: configNetworkAttrTypes(),
				Encode:    configNetworkFromObject,
				Decode:    configNetworkToObject,
				Elide:     resourcekit.KeepZero,
			}, func(p *devicePatch) *ui.Opt[ui.DeviceConfigNetwork] { return &p.ConfigNetwork }),
			resourcekit.CustomField[deviceKitModel, ui.Device, devicePatch]{
				Wires: []string{"port_overrides"}, Write: deviceWritePorts, Read: deviceReadPorts,
			},
			resourcekit.CustomField[deviceKitModel, ui.Device, devicePatch]{
				Wires: []string{"radio_table"}, Write: deviceWriteRadios, Read: deviceReadRadios,
			},
		}),

		// A device is hardware. Destroying the resource releases it from state;
		// forgetting the device is a separate, opt-in act.
		BeforeDelete: func(_ context.Context, model *deviceKitModel) (bool, diag.Diagnostics) {
			return model.ForgetOnDestroy.ValueBool(), nil
		},
	}
}

// deviceRestoreCreateValues fixes up the answer to a create, which can still
// carry the adopted flag and the name from before the adoption.
func deviceRestoreCreateValues(created *ui.Device, name string) {
	created.Adopted = true
	if name != "" {
		created.Name = name
	}
}

// devicePortOverrideElementType reads the element type off the served schema
// rather than restating it: the generated schema is the one place the shape
// already lives, and a restatement here would be a second copy that drifts.
func devicePortOverrideElementType(ctx context.Context) attr.Type {
	block := resource_device.DeviceResourceSchema(ctx).Blocks["port_override"]
	if block != nil {
		if setType, ok := block.Type().(basetypes.SetType); ok {
			return setType.ElemType
		}
	}
	// Unreachable while the schema declares port_override as a set block; the
	// test comparing against the served schema fails before this can matter.
	return types.ObjectType{}
}

// deviceRadioTableElementType reads the element type off the served schema
// rather than restating it, the same way devicePortOverrideElementType does --
// radio_table is a list ATTRIBUTE, not a block, so it comes off Attributes.
func deviceRadioTableElementType(ctx context.Context) attr.Type {
	attribute := resource_device.DeviceResourceSchema(ctx).Attributes["radio_table"]
	if attribute != nil {
		if listType, ok := attribute.GetType().(basetypes.ListType); ok {
			return listType.ElemType
		}
	}
	// Unreachable while the schema declares radio_table as a list attribute;
	// the test comparing against the served schema fails before this matters.
	return types.ObjectType{AttrTypes: radioTableAttrTypes()}
}
