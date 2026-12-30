package unifi

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
	resource_device "oddparts.dev/terraform-provider-unifi/internal/generated/resource_device"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
	"oddparts.dev/terraform-provider-unifi/unifi/util/retry"
)

// configNetworkToObject and configNetworkFromObject are ObjectField's Decode
// and Encode for config_network.
func configNetworkToObject(ctx context.Context, cn *ui.DeviceConfigNetwork) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	if cn == nil || (util.OrZero(cn.Type) == "" && util.OrZero(cn.IP) == "" && util.OrZero(cn.Gateway) == "" && util.OrZero(cn.Netmask) == "") {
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
		BondingEnabled: types.BoolValue(util.OrZero(cn.BondingEnabled)),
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
		Type:           new(model.Type.ValueString()),
		IP:             new(model.IP.ValueString()),
		Netmask:        new(model.Netmask.ValueString()),
		Gateway:        new(model.Gateway.ValueString()),
		DNS1:           new(model.DNS1.ValueString()),
		DNS2:           new(model.DNS2.ValueString()),
		DNSsuffix:      new(model.DNSsuffix.ValueString()),
		BondingEnabled: new(model.BondingEnabled.ValueBool()),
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
			return client.ForgetDevice(ctx, site, util.OrZero(device.MAC))
		},
		List: func(ctx context.Context, site string) ([]ui.Device, error) {
			return client.ListDevice(ctx, site)
		},
		GetID: func(s *ui.Device) string { return s.ID },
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
				state = util.OrZero(device.State).String()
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
// differently -- see the loop body. networks is needed only for the latter.
func deviceReconcilePortOverrides(
	ctx context.Context,
	prior types.Set,
	apiOverrides []ui.DevicePortOverrides,
	networks []ui.Network,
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
		if !found && devicePortSetsSomething(ctx, pm) {
			continue
		}
		reconcileBool := reconcileBool
		if !found {
			// None is set, and a false here would look like a declared one.
			reconcileBool = func(types.Bool, bool) types.Bool { return types.BoolNull() }
		}

		updated := pm

		updated.Name = reconcileString(pm.Name, util.OrZero(apiPO.Name))
		updated.PortProfileID = reconcileString(pm.PortProfileID, util.OrZero(apiPO.PortProfileID))
		updated.PoeMode = reconcileString(pm.PoeMode, util.OrZero(apiPO.PoeMode))
		updated.Dot1xCtrl = reconcileString(pm.Dot1xCtrl, util.OrZero(apiPO.Dot1XCtrl))
		updated.FecMode = reconcileString(pm.FecMode, util.OrZero(apiPO.FecMode))
		updated.Forward = reconcileString(pm.Forward, util.OrZero(apiPO.Forward))
		updated.NativeNetworkID = reconcileString(pm.NativeNetworkID, util.OrZero(apiPO.NATiveNetworkID))
		updated.SettingPreference = reconcileString(pm.SettingPreference, util.OrZero(apiPO.SettingPreference))
		updated.StormctrlType = reconcileString(pm.StormctrlType, util.OrZero(apiPO.StormctrlType))
		updated.TaggedVLANMgmt = reconcileString(pm.TaggedVLANMgmt, util.OrZero(apiPO.TaggedVLANMgmt))
		updated.VoiceNetworkID = reconcileString(pm.VoiceNetworkID, util.OrZero(apiPO.VoiceNetworkID))

		updated.Autoneg = reconcileBool(pm.Autoneg, util.OrZero(apiPO.Autoneg))
		updated.EgressRateLimitKbpsEnabled = reconcileBool(pm.EgressRateLimitKbpsEnabled, util.OrZero(apiPO.EgressRateLimitKbpsEnabled))
		updated.FlowControlEnabled = reconcileBool(pm.FlowControlEnabled, util.OrZero(apiPO.FlowControlEnabled))
		updated.FullDuplex = reconcileBool(pm.FullDuplex, util.OrZero(apiPO.FullDuplex))
		updated.Isolation = reconcileBool(pm.Isolation, util.OrZero(apiPO.Isolation))
		updated.LldpmedEnabled = reconcileBool(pm.LldpmedEnabled, util.OrZero(apiPO.LldpmedEnabled))
		updated.LldpmedNotifyEnabled = reconcileBool(pm.LldpmedNotifyEnabled, util.OrZero(apiPO.LldpmedNotifyEnabled))
		updated.PortKeepaliveEnabled = reconcileBool(pm.PortKeepaliveEnabled, util.OrZero(apiPO.PortKeepaliveEnabled))
		updated.PortSecurityEnabled = reconcileBool(pm.PortSecurityEnabled, util.OrZero(apiPO.PortSecurityEnabled))
		updated.StormctrlBroadcastEnabled = reconcileBool(pm.StormctrlBroadcastEnabled, util.OrZero(apiPO.StormctrlBroadcastastEnabled))
		updated.StormctrlMcastEnabled = reconcileBool(pm.StormctrlMcastEnabled, util.OrZero(apiPO.StormctrlMcastEnabled))
		updated.StormctrlUcastEnabled = reconcileBool(pm.StormctrlUcastEnabled, util.OrZero(apiPO.StormctrlUcastEnabled))
		updated.StpPortMode = reconcileBool(pm.StpPortMode, util.OrZero(apiPO.StpPortMode))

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
		if util.OrZero(apiPO.OpMode) == "" {
			updated.OpMode = types.StringValue("switch")
		} else {
			updated.OpMode = types.StringValue(util.OrZero(apiPO.OpMode))
		}

		// The controller stores the tagged networks as a mode and the ones left
		// out, so a network added since reads back as tagged.
		if !pm.TaggedNetworkIDs.IsNull() {
			mode := util.OrZero(apiPO.TaggedVLANMgmt)
			if mode == "" {
				mode = "auto"
			}
			universe := portProfileTaggedNetworkUniverse(networks, util.OrZero(apiPO.NATiveNetworkID))
			set, setDiags := reconcileStringSet(
				portProfileActualTaggedNetworkIDs(mode, universe, apiPO.ExcludedNetworkIDs))
			diags.Append(setDiags...)
			updated.TaggedNetworkIDs = set
		}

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

// devicePortSetsSomething reports a block whose loss on the controller is
// drift. The controller has nothing to lose for one that sets nothing. Off and
// zero are settings.
func devicePortSetsSomething(ctx context.Context, m portOverrideModel) bool {
	object, _ := types.ObjectValueFrom(ctx, m.AttributeTypes(), m)
	for name, value := range object.Attributes() {
		switch name {
		case "index":
			continue
		case "op_mode":
			if m.OpMode.ValueString() == "switch" {
				continue
			}
		}
		if known(value) {
			return true
		}
	}
	return false
}

// devicePortsKey is the private-state key recording that port_override mirrors
// every override the controller holds. An import sets it to true; an apply sets
// it to the ports it declared, or clears it when they are not all of them. From
// then on state holds only declared ports, as state without the key does.
const devicePortsKey = "all_ports"

// devicePorts carries that record between the wrappers in
// device_kit_resource.go and deviceReadPorts, through the context.
type devicePorts struct {
	mirror bool // read every override
	whole  bool // set after a write: state holds every override
	// imported marks a write to a mirrored state, and applied the ports the
	// last apply declared there: the rest of that state is not ours to remove.
	imported bool
	applied  []int64
	// outlets are those the last apply declared, nil when it left them out.
	outlets []int64
	// outletsReset marks a write that reset some of them.
	outletsReset bool
	// prior and plan are set for an update.
	prior, plan *deviceKitModel
}

// deviceOutletsKey is the private-state key that holds devicePorts.outlets.
// State alone cannot tell: it lists every outlet while none is declared.
const deviceOutletsKey = "outlets"

type devicePortsContext struct{}

// deviceMirrorPortOverrides reads every override the controller holds. A
// member stays null while it is zero, because the SDK does not say whether the
// controller reported a zero or nothing; prior keeps the form it had.
func deviceMirrorPortOverrides(
	ctx context.Context, prior types.Set, overrides []ui.DevicePortOverrides, networks []ui.Network,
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
		tagged, ok := was["tagged_networkconf_ids"]
		declaresTagged := ok && !tagged.IsNull()
		for name, attrType := range attrTypes {
			seed[name] = unknownOf(ctx, attrType)
			value, ok := was[name]
			switch {
			case ok && !value.IsNull():
				seed[name] = value
			// An import reads the stored form, and a declared list stands for it.
			case name == "tagged_networkconf_ids",
				declaresTagged && (name == "excluded_networkconf_ids" || name == "tagged_vlan_mgmt" || name == "forward"):
				seed[name] = deviceNullOf(ctx, attrType)
			}
		}
		seed["index"] = types.Int64Value(*override.PortIDX)
		set, d := types.SetValue(types.ObjectType{AttrTypes: attrTypes},
			[]attr.Value{types.ObjectValueMust(attrTypes, seed)})
		diags.Append(d...)
		read, d := deviceReconcilePortOverrides(ctx, set, []ui.DevicePortOverrides{override}, networks)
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
				members[name] = deviceNullOf(ctx, attrTypes[name])
			}
		}
		elements = append(elements, types.ObjectValueMust(attrTypes, members))
	}
	mirrored, d := types.SetValue(types.ObjectType{AttrTypes: attrTypes}, elements)
	diags.Append(d...)
	return mirrored, diags
}

// deviceKeepUnsent puts the planned value back where someone changed a member
// since the refresh and the update did not send it. Terraform insists on the
// plan here, and the next refresh shows the change.
func deviceKeepUnsent(
	ctx context.Context, list, key string, prior, planned, read []attr.Value,
) ([]attr.Value, diag.Diagnostics) {
	byKey := func(elements []attr.Value) map[string]types.Object {
		entries := map[string]types.Object{}
		for _, element := range elements {
			if object, ok := element.(types.Object); ok {
				entries[object.Attributes()[key].String()] = object
			}
		}
		return entries
	}
	before, answer := byKey(prior), byKey(read)
	kept := slices.Clone(read)
	var differs []string
	for i, element := range planned {
		want, _ := element.(types.Object)
		id := want.Attributes()[key].String()
		was, held := before[id]
		got, found := answer[id]
		if !held {
			continue
		}
		unsent, members, same := was.Attributes(), got.Attributes(), true
		for name, value := range want.Attributes() {
			if value.IsUnknown() {
				continue
			}
			if !value.Equal(unsent[name]) {
				same = false
			} else if found && !value.IsNull() {
				if !sameValue(ctx, value, members[name]) {
					differs = append(differs, fmt.Sprintf("%s[%s].%s", list, id, name))
				}
				members[name] = value
			}
		}
		if found {
			at := slices.IndexFunc(kept, got.Equal)
			kept[at] = types.ObjectValueMust(got.AttributeTypes(ctx), members)
		} else if same {
			kept = slices.Insert(kept, min(i, len(kept)), attr.Value(was))
			differs = append(differs, fmt.Sprintf("%s[%s]", list, id))
		}
	}
	var diags diag.Diagnostics
	if len(differs) > 0 {
		sort.Strings(differs)
		diags.AddWarning("Device Differs On The Controller",
			"Someone changed these since the plan, and this update left them alone: "+strings.Join(differs, ", ")+
				". The next plan will propose the configured value.")
	}
	return kept, diags
}

// sameValue also takes a zero for an absence, and two spellings for one value.
func sameValue(ctx context.Context, a, b attr.Value) bool {
	if a.Equal(b) || resourcekit.IsZero(ctx, a) && resourcekit.IsZero(ctx, b) {
		return true
	}
	known, ok := a.(basetypes.StringValuableWithSemanticEquals)
	other, ok2 := b.(basetypes.StringValuable)
	if !ok || !ok2 {
		return false
	}
	same, _ := known.StringSemanticEquals(ctx, other)
	return same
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

// deviceNetworks reads the site's networks, once per operation and only if a
// port declares tagged_networkconf_ids.
type deviceNetworks func() ([]ui.Network, error)

func devicePrefetchNetworks(client *ui.ApiClient) func(context.Context, string) (any, diag.Diagnostics) {
	return func(ctx context.Context, site string) (any, diag.Diagnostics) {
		return deviceNetworks(sync.OnceValues(func() ([]ui.Network, error) {
			return client.ListNetwork(ctx, site)
		})), nil
	}
}

func devicePortsDeclareTagged(ports types.Set) bool {
	return slices.ContainsFunc(ports.Elements(), func(element attr.Value) bool {
		object, ok := element.(types.Object)
		if !ok {
			return false
		}
		tagged, ok := object.Attributes()["tagged_networkconf_ids"]
		return ok && !tagged.IsNull()
	})
}

// deviceReadPorts rebuilds port_override from what is known. A null one stays
// null, or the next plan would remove ports nobody declared; see devicePortsKey.
func deviceReadPorts(
	ctx context.Context, sdk *ui.Device, in resourcekit.Received[deviceKitModel], model *deviceKitModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	var networks []ui.Network
	if load, ok := in.Prefetched.(deviceNetworks); ok && devicePortsDeclareTagged(model.PortOverride) {
		var err error
		if networks, err = load(); err != nil {
			diags.AddError("Error Reading Networks for Device",
				"Could not read the site network inventory: "+resourcekit.DiagErrorText(err))
			return diags
		}
	}
	ports, _ := ctx.Value(devicePortsContext{}).(*devicePorts)
	if ports == nil {
		ports = &devicePorts{}
	}

	// Only an import leaves this null. forget_on_destroy stays null, so that
	// only an applied configuration can have a destroy forget the device.
	if model.AllowAdoption.IsNull() {
		model.AllowAdoption = types.BoolValue(true)
	}

	if ports.mirror {
		mirrored, d := deviceMirrorPortOverrides(ctx, model.PortOverride, sdk.PortOverrides, networks)
		diags.Append(d...)
		model.PortOverride = mirrored
	} else if model.PortOverride.IsNull() || model.PortOverride.IsUnknown() {
		// A listed device's zero model carries an untyped null here, which the
		// framework rejects with MISSING TYPE.
		if model.PortOverride.ElementType(ctx) == nil {
			model.PortOverride = types.SetNull(devicePortOverrideElementType(ctx))
		}
	} else {
		reconciled, d := deviceReconcilePortOverrides(ctx, model.PortOverride, sdk.PortOverrides, networks)
		diags.Append(d...)
		if !diags.HasError() {
			model.PortOverride = reconciled
		}
	}
	if mirrored, d := deviceMirrorPortOverrides(ctx, model.PortOverride, sdk.PortOverrides, networks); !d.HasError() {
		ports.whole = mirrored.Equal(model.PortOverride)
	}
	if ports.plan != nil && known(ports.plan.PortOverride) && known(model.PortOverride) {
		elements, d := deviceKeepUnsent(ctx, "port_override", "index", ports.prior.PortOverride.Elements(),
			ports.plan.PortOverride.Elements(), model.PortOverride.Elements())
		diags.Append(d...)
		model.PortOverride = types.SetValueMust(model.PortOverride.ElementType(ctx), elements)
	}
	return diags
}

// deviceReadOutlets reads the outlets the last apply declared, or every outlet
// when it declared none.
func deviceReadOutlets(
	ctx context.Context, sdk *ui.Device, in resourcekit.Received[deviceKitModel], model *deviceKitModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	held, _ := ctx.Value(devicePortsContext{}).(*devicePorts)
	declared := held != nil && held.outlets != nil
	if !declared && in.Written && (held == nil || !held.outletsReset) && known(in.Known.OutletOverrides) {
		model.OutletOverrides = in.Known.OutletOverrides // nothing was sent
		return nil
	}
	reported := map[int64]attr.Value{}
	order := []int64{}
	for _, outlet := range sdk.OutletOverrides {
		object, d := deviceOutletToObject(ctx, outlet)
		diags.Append(d...)
		reported[util.OrZero(outlet.Index)] = object
		order = append(order, util.OrZero(outlet.Index))
	}
	if declared {
		var was []outletOverrideModel
		diags.Append(in.Known.OutletOverrides.ElementsAs(ctx, &was, false)...)
		order = order[:0]
		for _, outlet := range was {
			order = append(order, outlet.Index.ValueInt64())
		}
	}
	elements := []attr.Value{}
	for _, index := range order {
		if outlet, ok := reported[index]; ok {
			elements = append(elements, outlet)
		}
	}
	if declared && held.plan != nil && known(held.plan.OutletOverrides) {
		kept, d := deviceKeepUnsent(ctx, "outlet_overrides", "index", held.prior.OutletOverrides.Elements(),
			held.plan.OutletOverrides.Elements(), elements)
		diags.Append(d...)
		elements = kept
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: outletOverrideAttrTypes()}, elements)
	diags.Append(d...)
	model.OutletOverrides = list
	return diags
}

// deviceReadRadios is deviceReadPorts for radio_table. That one is computed, so
// an unconfigured create plans it unknown, and it becomes null here. An import
// reads every radio.
func deviceReadRadios(
	ctx context.Context, sdk *ui.Device, in resourcekit.Received[deviceKitModel], model *deviceKitModel,
) diag.Diagnostics {
	if in.Imported && len(sdk.RadioTable) > 0 {
		model.RadioTable = deviceEveryRadio(ctx, sdk.RadioTable)
	}
	if model.RadioTable.IsNull() || model.RadioTable.IsUnknown() {
		model.RadioTable = types.ListNull(deviceRadioTableElementType(ctx))
		return nil
	}
	reconciled, diags := deviceReconcileRadioTable(ctx, model.RadioTable, sdk.RadioTable)
	if !diags.HasError() {
		model.RadioTable = reconciled
	}
	if held, _ := ctx.Value(devicePortsContext{}).(*devicePorts); held != nil && held.plan != nil && known(held.plan.RadioTable) {
		elements, d := deviceKeepUnsent(ctx, "radio_table", "name", held.prior.RadioTable.Elements(),
			held.plan.RadioTable.Elements(), model.RadioTable.Elements())
		diags.Append(d...)
		model.RadioTable = types.ListValueMust(model.RadioTable.ElementType(ctx), elements)
	}
	return diags
}

// deviceEveryRadio names each reported radio and leaves the rest unknown, for
// the reconcile to read.
func deviceEveryRadio(ctx context.Context, radios []ui.DeviceRadioTable) types.List {
	attrTypes := radioTableAttrTypes()
	elements := []attr.Value{}
	for _, radio := range radios {
		if util.OrZero(radio.Name) == "" {
			continue
		}
		members := map[string]attr.Value{}
		for name, attrType := range attrTypes {
			members[name] = unknownOf(ctx, attrType)
		}
		members["name"] = types.StringPointerValue(radio.Name)
		elements = append(elements, types.ObjectValueMust(attrTypes, members))
	}
	return types.ListValueMust(types.ObjectType{AttrTypes: attrTypes}, elements)
}

// unknownOf is an unknown value of a schema type, which always has one.
func unknownOf(ctx context.Context, attrType attr.Type) attr.Value {
	unknown, _ := attrType.ValueFromTerraform(ctx, tftypes.NewValue(attrType.TerraformType(ctx), tftypes.UnknownValue))
	return unknown
}

// deviceNullOf is a null value of a schema type.
func deviceNullOf(ctx context.Context, attrType attr.Type) attr.Value {
	null, _ := attrType.ValueFromTerraform(ctx, tftypes.NewValue(attrType.TerraformType(ctx), nil))
	return null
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
		if util.OrZero(r.Name) != "" {
			apiByName[util.OrZero(r.Name)] = r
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

		updated.Radio = reconcileString(pm.Radio, util.OrZero(apiR.Radio))
		updated.Channel = reconcileString(pm.Channel, util.OrZero(apiR.Channel))
		updated.TxPower = reconcileString(pm.TxPower, util.OrZero(apiR.TxPower))
		updated.TxPowerMode = reconcileString(pm.TxPowerMode, util.OrZero(apiR.TxPowerMode))
		updated.Name = reconcileString(pm.Name, util.OrZero(apiR.Name))

		updated.MinRssiEnabled = reconcileBool(pm.MinRssiEnabled, util.OrZero(apiR.MinRssiEnabled))
		updated.HardNoiseFloorEnabled = reconcileBool(pm.HardNoiseFloorEnabled, util.OrZero(apiR.HardNoiseFloorEnabled))
		updated.LoadbalanceEnabled = reconcileBool(pm.LoadbalanceEnabled, util.OrZero(apiR.LoadbalanceEnabled))
		updated.SensLevelEnabled = reconcileBool(pm.SensLevelEnabled, util.OrZero(apiR.SensLevelEnabled))
		updated.VwireEnabled = reconcileBool(pm.VwireEnabled, util.OrZero(apiR.VwireEnabled))

		updated.Ht = reconcileInt64(pm.Ht, apiR.Ht)
		// A floor whose switch is off was not sent, so it stands as configured.
		if !switchedOff(pm.MinRssiEnabled) || !known(pm.MinRssi) {
			updated.MinRssi = reconcileInt64(pm.MinRssi, apiR.MinRssi)
		}
		updated.AntennaGain = reconcileInt64(pm.AntennaGain, apiR.AntennaGain)
		updated.AntennaID = reconcileInt64(pm.AntennaID, apiR.AntennaID)
		updated.Maxsta = reconcileInt64(pm.Maxsta, apiR.Maxsta)
		if !switchedOff(pm.SensLevelEnabled) || !known(pm.SensLevel) {
			updated.SensLevel = reconcileInt64(pm.SensLevel, apiR.SensLevel)
		}

		// dfs is discarded on write (behavior.json), so a value the practitioner
		// set must not be overwritten by the controller's own -- that would diff
		// forever. It is Optional+Computed, though, so an unset one is Unknown
		// and has to resolve to a known value; take the controller's only then.
		if pm.Dfs.IsUnknown() {
			updated.Dfs = types.BoolValue(util.OrZero(apiR.Dfs))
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
		Patch:    devicePatchBackend(nil, nil),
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
			// a nil New panics.
			resourcekit.ReadOnly(resourcekit.StringLikeField[deviceKitModel, ui.Device, hwtypes.MACAddress]{
				Wire:  "mac",
				Model: func(m *deviceKitModel) *hwtypes.MACAddress { return &m.MAC },
				SDK:   func(s *ui.Device) **string { return &s.MAC },
				New: func(v basetypes.StringValue) hwtypes.MACAddress {
					return hwtypes.MACAddress{StringValue: v}
				},
				Elide: resourcekit.NullZero,
			}),
			// The SDK gives state a type of its own, which no kind maps.
			resourcekit.ReadOnly(resourcekit.CustomField[deviceKitModel, ui.Device, devicePatch]{
				Wires: []string{"state"},
				Read: func(
					_ context.Context, sdk *ui.Device, _ resourcekit.Received[deviceKitModel], model *deviceKitModel,
				) diag.Diagnostics {
					model.State = types.Int64Value(int64(util.OrZero(sdk.State)))
					return nil
				},
			}),
			resourcekit.CustomField[deviceKitModel, ui.Device, devicePatch]{
				Wires: []string{"outlet_overrides"}, Write: deviceWriteOutlets, Read: deviceReadOutlets,
			},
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
	created.Adopted = new(true)
	if name != "" {
		created.Name = new(name)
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
