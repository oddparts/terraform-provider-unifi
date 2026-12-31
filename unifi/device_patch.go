package unifi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
	"oddparts.dev/terraform-provider-unifi/unifi/util/retry"
)

// devicePatch is one write to a device. Ports and radios are written by key,
// each in a request of its own.
type devicePatch struct {
	ui.DevicePatch
	Ports  []ui.DevicePortOverridesPatch `json:"port_overrides,omitempty"`
	Radios []ui.DeviceRadioTablePatch    `json:"radio_table,omitempty"`
	// RemovedPorts are the ports whose override goes.
	RemovedPorts []int64 `json:"-"`
	// Outlets and RemovedOutlets are the same for the outlets of a PDU.
	Outlets        []jsonObject `json:"outlet_overrides,omitempty"`
	RemovedOutlets []int64      `json:"-"`
}

type deviceChange = resourcekit.Change[deviceKitModel]

// devicePatchBackend writes a device. Its create adopts one: a device is
// hardware the controller has already heard from.
func devicePatchBackend(client *ui.ApiClient, locks *siteLocks) resourcekit.Patcher[deviceKitModel, ui.Device] {
	return resourcekit.PatchBackend[deviceKitModel, ui.Device, devicePatch]{
		Create: func(ctx context.Context, site string, c deviceChange, p *devicePatch) (*ui.Device, error) {
			id, err := deviceAdopt(ctx, client, site, c.Plan)
			if err != nil {
				return nil, err
			}
			defer locks.lock(deviceLockKey(site, id))()
			created, err := writeDevice(ctx, client, site, id, p)
			if err != nil {
				return nil, err
			}
			name, _ := p.Name.Get()
			deviceRestoreCreateValues(created, name)
			return created, nil
		},
		Patch: func(ctx context.Context, site, id string, p *devicePatch) (*ui.Device, error) {
			defer locks.lock(deviceLockKey(site, id))()
			return writeDevice(ctx, client, site, id, p)
		},
		Trim: deviceOnlyConfigured,
	}
}

// deviceLockKey names one device for Client.deviceLocks.
func deviceLockKey(site, id string) string { return site + "/" + id }

// deviceOnlyConfigured drops what the plan merely carried over from state. An
// attribute has the name of the member it writes.
func deviceOnlyConfigured(c deviceChange, p *devicePatch) {
	config, patch := reflect.ValueOf(c.Config).Elem(), reflect.ValueOf(&p.DevicePatch).Elem()
	unset := map[string]bool{}
	for i := range config.NumField() {
		if value, ok := config.Field(i).Interface().(attr.Value); ok {
			unset[config.Type().Field(i).Tag.Get("tfsdk")] = value.IsNull()
		}
	}
	for i := range patch.NumField() {
		if name, _, _ := strings.Cut(patch.Type().Field(i).Tag.Get("json"), ","); unset[name] {
			patch.Field(i).SetZero()
		}
	}
}

func writeDevice(ctx context.Context, client *ui.ApiClient, site, id string, p *devicePatch) (*ui.Device, error) {
	if err := writeDevicePorts(ctx, client, site, id, p); err != nil {
		return nil, fmt.Errorf("could not update the port overrides: %w", err)
	}
	if len(p.Radios) > 0 {
		if _, err := client.PatchDeviceRadios(ctx, site, id, p.Radios); err != nil {
			return nil, fmt.Errorf("could not update the radio table: %w", err)
		}
	}
	if err := writeDeviceOutlets(ctx, client, site, id, p); err != nil {
		return nil, fmt.Errorf("could not update the outlets: %w", err)
	}
	return keepingV1(client, "device", client.PatchDevice, client.GetDevice, nil)(ctx, site, id, &p.DevicePatch)
}

func writeDevicePorts(ctx context.Context, client *ui.ApiClient, site, id string, p *devicePatch) error {
	ports := p.Ports
	tagged := slices.ContainsFunc(ports, func(port ui.DevicePortOverridesPatch) bool { return !port.TaggedNetworkIDs.IsZero() })
	if deviceNamesSwitchMode(ports) || len(p.RemovedPorts) > 0 || tagged {
		device, err := client.GetDevice(ctx, site, id)
		if err != nil {
			return err
		}
		stored := device.PortOverrides
		if tagged {
			if err := deviceExcludeUntagged(ctx, client, site, ports, stored); err != nil {
				return err
			}
		}
		ports = deviceDropSwitchMode(ports, stored)
		if len(ports) == 0 && len(stored) > 0 && !slices.ContainsFunc(stored, func(port ui.DevicePortOverrides) bool {
			return port.PortIDX == nil || !slices.Contains(p.RemovedPorts, *port.PortIDX)
		}) {
			// Network 11 ignores an empty list, so one override that sets nothing stays.
			return client.Do(ctx, http.MethodPut,
				"api/s/"+url.PathEscape(site)+"/rest/device/"+url.PathEscape(id),
				map[string]any{"port_overrides": []any{map[string]any{"port_idx": stored[0].PortIDX}}}, nil)
		}
	}
	if len(ports) == 0 && len(p.RemovedPorts) == 0 {
		return nil
	}
	_, err := client.PatchDevicePorts(ctx, site, id, ports, p.RemovedPorts)
	return err
}

// deviceExcludeUntagged replaces each port's tagged networks with the exclusion
// list the controller stores, leaving the port's native network out of both.
func deviceExcludeUntagged(
	ctx context.Context, client *ui.ApiClient, site string,
	ports []ui.DevicePortOverridesPatch, stored []ui.DevicePortOverrides,
) error {
	networks, err := client.ListNetwork(ctx, site)
	if err != nil {
		return fmt.Errorf("could not read the site network inventory: %w", err)
	}
	natives := map[int64]string{}
	for _, port := range stored {
		natives[util.OrZero(port.PortIDX)] = util.OrZero(port.NATiveNetworkID)
	}
	for i := range ports {
		index, _ := ports[i].PortIDX.Get()
		included, ok := ports[i].TaggedNetworkIDs.Get()
		if !ok {
			continue
		}
		native, ok := ports[i].NATiveNetworkID.Get()
		if !ok {
			native = natives[index]
		}
		excluded, invalid := portProfileExcludedNetworkIDs(portProfileTaggedNetworkUniverse(networks, native), included)
		if len(invalid) > 0 {
			return fmt.Errorf("port_override index %d: tagged_networkconf_ids contains IDs that are not "+
				"eligible tagged networks in this site: %v", index, invalid)
		}
		// block_all says it all, so it takes no list.
		if len(included) == 0 {
			excluded = []string{}
		}
		ports[i].ExcludedNetworkIDs = ui.SetSlice(excluded)
		ports[i].TaggedNetworkIDs = ui.OptSlice[string]{}
	}
	return nil
}

// deviceAdopt finds the planned device by its MAC, adopts it if need be, and
// returns its id.
func deviceAdopt(ctx context.Context, client *ui.ApiClient, site string, plan *deviceKitModel) (string, error) {
	mac := cleanMAC(plan.MAC.ValueString())
	if mac == "" {
		return "", errors.New("no MAC address specified, please import the device using terraform import")
	}
	var device *ui.Device
	// A device that has only just started informing is not there yet.
	err := retry.RetryContext(ctx, 2*time.Minute, func() *retry.RetryError {
		found, err := client.GetDeviceByMAC(ctx, site, mac)
		if err != nil {
			return retry.RetryableError(err)
		}
		device = found
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("could not read the device with MAC %s: %w", mac, err)
	}
	if device == nil {
		return "", fmt.Errorf("no device has MAC %s", mac)
	}
	if util.OrZero(device.Adopted) {
		return device.ID, nil
	}
	if !plan.AllowAdoption.ValueBool() {
		return "", errors.New("the device must be adopted before it can be managed")
	}
	if err := client.AdoptDevice(ctx, site, mac); err != nil {
		return "", fmt.Errorf("could not adopt the device with MAC %s: %w", mac, err)
	}
	device, err = deviceWaitForState(ctx, client, site, mac, ui.DeviceStateConnected, []ui.DeviceState{
		ui.DeviceStateAdopting, ui.DeviceStatePending, ui.DeviceStateProvisioning, ui.DeviceStateUpgrading,
	}, 3*time.Minute)
	if err != nil {
		return "", fmt.Errorf("could not wait for the device's adoption: %w", err)
	}
	return device.ID, nil
}

func deviceNamesSwitchMode(ports []ui.DevicePortOverridesPatch) bool {
	for _, port := range ports {
		if mode, _ := port.OpMode.Get(); mode == "switch" {
			return true
		}
	}
	return false
}

// deviceDropSwitchMode leaves op_mode = "switch" out for a port already in that
// mode, because a gateway refuses it there, and then a port with nothing left.
func deviceDropSwitchMode(
	ports []ui.DevicePortOverridesPatch, stored []ui.DevicePortOverrides,
) []ui.DevicePortOverridesPatch {
	other := map[int64]bool{}
	for _, port := range stored {
		if port.PortIDX != nil {
			other[*port.PortIDX] = util.OrZero(port.OpMode) != "" && util.OrZero(port.OpMode) != "switch"
		}
	}
	var out []ui.DevicePortOverridesPatch
	for _, port := range ports {
		index, _ := port.PortIDX.Get()
		if mode, _ := port.OpMode.Get(); mode == "switch" && !other[index] {
			port.OpMode = ui.Opt[string]{}
		}
		if !reflect.DeepEqual(port, ui.DevicePortOverridesPatch{PortIDX: port.PortIDX}) {
			out = append(out, port)
		}
	}
	return out
}

func known(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

func switchedOff(v types.Bool) bool { return known(v) && !v.ValueBool() }

func putString(to *ui.Opt[string], v types.String) {
	if known(v) {
		*to = ui.Set(v.ValueString())
	}
}

func putBool(to *ui.Opt[bool], v types.Bool) {
	if known(v) {
		*to = ui.Set(v.ValueBool())
	}
}

func putInt64(to *ui.Opt[int64], v types.Int64) {
	if known(v) {
		*to = ui.Set(v.ValueInt64())
	}
}

func putAll[E any](ctx context.Context, to *ui.OptSlice[E], v interface {
	attr.Value
	ElementsAs(ctx context.Context, target any, allowUnhandled bool) diag.Diagnostics
},
) diag.Diagnostics {
	if !known(v) {
		return nil
	}
	values := []E{}
	diags := v.ElementsAs(ctx, &values, true)
	*to = ui.SetSlice(values)
	return diags
}

// deviceChanged leaves out of an entry the members that before writes alike, and
// reports whether any are left.
func deviceChanged[E any](entry, before E) (E, bool) {
	now, was := reflect.ValueOf(&entry).Elem(), reflect.ValueOf(before)
	for i := range now.NumField() {
		if reflect.DeepEqual(now.Field(i).Interface(), was.Field(i).Interface()) {
			now.Field(i).SetZero()
		}
	}
	return entry, !now.IsZero()
}

// deviceWritePorts writes one patch per port, the last block for it winning. It
// reads the configuration, as the plan also holds what a read filled in.
func deviceWritePorts(ctx context.Context, c deviceChange, p *devicePatch) diag.Diagnostics {
	if c.Config.PortOverride.IsUnknown() {
		return nil
	}
	var blocks []portOverrideModel
	var diags diag.Diagnostics
	if !c.Config.PortOverride.IsNull() {
		diags = c.Config.PortOverride.ElementsAs(ctx, &blocks, false)
	}
	removed, d := deviceRemovedPorts(ctx, c, blocks)
	diags.Append(d...)
	p.RemovedPorts = removed
	before := map[int64]ui.DevicePortOverridesPatch{}
	if c.Prior != nil && known(c.Prior.PortOverride) {
		var prior []portOverrideModel
		diags.Append(c.Prior.PortOverride.ElementsAs(ctx, &prior, false)...)
		for _, m := range prior {
			was, _ := devicePortPatch(ctx, m)
			// Keep the stored mode/forward from prior state rather than re-deriving
			// from tagged_networkconf_ids, so drift on those fields is detected.
			if known(m.TaggedNetworkIDs) {
				was.TaggedVLANMgmt, was.Forward = ui.Opt[string]{}, ui.Opt[string]{}
				putString(&was.TaggedVLANMgmt, m.TaggedVLANMgmt)
				putString(&was.Forward, m.Forward)
			}
			before[m.Index.ValueInt64()] = was
		}
	}
	at := map[int64]int{}
	for _, m := range blocks {
		whole, d := devicePortPatch(ctx, m)
		diags.Append(d...)
		index := m.Index.ValueInt64()
		port, changed := deviceChanged(whole, before[index])
		if !whole.TaggedNetworkIDs.IsZero() && (!port.NATiveNetworkID.IsZero() || !port.TaggedNetworkIDs.IsZero() ||
			!port.TaggedVLANMgmt.IsZero() || !port.Forward.IsZero() || !port.ExcludedNetworkIDs.IsZero()) {
			port.TaggedNetworkIDs, port.TaggedVLANMgmt, port.Forward = whole.TaggedNetworkIDs, whole.TaggedVLANMgmt, whole.Forward
		}
		if m.Index.IsUnknown() || !changed {
			continue
		}
		port.PortIDX = ui.Set(index)
		if i, ok := at[index]; ok {
			p.Ports[i] = port
			continue
		}
		at[index] = len(p.Ports)
		p.Ports = append(p.Ports, port)
	}
	return diags
}

// deviceRemovedPorts is every port an apply declared and blocks no longer do.
// A port that only an import put in state is not among them.
func deviceRemovedPorts(ctx context.Context, c deviceChange, blocks []portOverrideModel) ([]int64, diag.Diagnostics) {
	declared := make([]int64, 0, len(blocks))
	for _, block := range blocks {
		if block.Index.IsUnknown() {
			return nil, nil
		}
		declared = append(declared, block.Index.ValueInt64())
	}
	var was []int64
	var diags diag.Diagnostics
	if ports, _ := ctx.Value(devicePortsContext{}).(*devicePorts); ports != nil && ports.imported {
		was, ports.applied = ports.applied, declared
	} else if c.Prior != nil && known(c.Prior.PortOverride) {
		var prior []portOverrideModel
		diags = c.Prior.PortOverride.ElementsAs(ctx, &prior, false)
		for _, block := range prior {
			was = append(was, block.Index.ValueInt64())
		}
	}
	return slices.DeleteFunc(was, func(port int64) bool { return slices.Contains(declared, port) }), diags
}

// devicePortPatch keeps tagged_networkconf_ids in the patch, so that a change to
// it alone is a change; deviceExcludeUntagged swaps it for the stored form.
func devicePortPatch(ctx context.Context, m portOverrideModel) (ui.DevicePortOverridesPatch, diag.Diagnostics) {
	var p ui.DevicePortOverridesPatch
	putString(&p.Name, m.Name)
	putString(&p.PortProfileID, m.PortProfileID)
	putString(&p.OpMode, m.OpMode)
	putString(&p.PoeMode, m.PoeMode)
	putString(&p.Dot1XCtrl, m.Dot1xCtrl)
	putString(&p.FecMode, m.FecMode)
	putString(&p.Forward, m.Forward)
	putString(&p.NATiveNetworkID, m.NativeNetworkID)
	putString(&p.SettingPreference, m.SettingPreference)
	putString(&p.StormctrlType, m.StormctrlType)
	putString(&p.TaggedVLANMgmt, m.TaggedVLANMgmt)
	putString(&p.VoiceNetworkID, m.VoiceNetworkID)
	putBool(&p.Autoneg, m.Autoneg)
	putBool(&p.EgressRateLimitKbpsEnabled, m.EgressRateLimitKbpsEnabled)
	putBool(&p.FlowControlEnabled, m.FlowControlEnabled)
	putBool(&p.FullDuplex, m.FullDuplex)
	putBool(&p.Isolation, m.Isolation)
	putBool(&p.LldpmedEnabled, m.LldpmedEnabled)
	putBool(&p.LldpmedNotifyEnabled, m.LldpmedNotifyEnabled)
	putBool(&p.PortKeepaliveEnabled, m.PortKeepaliveEnabled)
	putBool(&p.PortSecurityEnabled, m.PortSecurityEnabled)
	putBool(&p.StormctrlBroadcastastEnabled, m.StormctrlBroadcastEnabled)
	putBool(&p.StormctrlMcastEnabled, m.StormctrlMcastEnabled)
	putBool(&p.StormctrlUcastEnabled, m.StormctrlUcastEnabled)
	putBool(&p.StpPortMode, m.StpPortMode)
	putInt64(&p.EgressRateLimitKbps, m.EgressRateLimitKbps)
	putInt64(&p.MirrorPortIDX, m.MirrorPortIDX)
	putInt64(&p.PriorityQueue1Level, m.PriorityQueue1Level)
	putInt64(&p.PriorityQueue2Level, m.PriorityQueue2Level)
	putInt64(&p.PriorityQueue3Level, m.PriorityQueue3Level)
	putInt64(&p.PriorityQueue4Level, m.PriorityQueue4Level)
	putInt64(&p.Speed, m.Speed)
	putInt64(&p.StormctrlBroadcastastLevel, m.StormctrlBroadcastLevel)
	putInt64(&p.StormctrlBroadcastastRate, m.StormctrlBroadcastRate)
	putInt64(&p.StormctrlMcastLevel, m.StormctrlMcastLevel)
	putInt64(&p.StormctrlMcastRate, m.StormctrlMcastRate)
	putInt64(&p.StormctrlUcastLevel, m.StormctrlUcastLevel)
	putInt64(&p.StormctrlUcastRate, m.StormctrlUcastRate)
	if known(m.Dot1XIDleTimeout) {
		p.Dot1XIDleTimeout = ui.Set(*util.DurationUnitsPtr(m.Dot1XIDleTimeout, time.Second))
	}
	if known(m.TaggedNetworkIDs) {
		// Validation has already refused a configured mode or forward that differs.
		mode, _ := resolvePortProfileVLANMode(true, len(m.TaggedNetworkIDs.Elements()), false, "")
		forward, _ := resolvePortProfileForward(mode, "")
		p.TaggedVLANMgmt, p.Forward = ui.Set(mode), ui.Set(forward)
	}
	diags := putAll(ctx, &p.AggregateMembers, m.AggregateMembers)
	diags.Append(putAll(ctx, &p.TaggedNetworkIDs, m.TaggedNetworkIDs)...)
	if ids, ok := p.TaggedNetworkIDs.Get(); ok {
		slices.Sort(ids)
	}
	diags.Append(putAll(ctx, &p.ExcludedNetworkIDs, m.ExcludedNetworkIDs)...)
	diags.Append(putAll(ctx, &p.MulticastRouterNetworkIDs, m.MulticastRouterNetworkconfIDs)...)
	diags.Append(putAll(ctx, &p.PortSecurityMACAddress, m.PortSecurityMACAddress)...)
	return p, diags
}

// deviceWriteRadios is deviceWritePorts for radio_table, keyed by name.
func deviceWriteRadios(ctx context.Context, c deviceChange, p *devicePatch) diag.Diagnostics {
	if !known(c.Config.RadioTable) {
		return nil
	}
	var blocks []radioTableModel
	diags := c.Config.RadioTable.ElementsAs(ctx, &blocks, false)
	before := map[string]ui.DeviceRadioTablePatch{}
	if c.Prior != nil && known(c.Prior.RadioTable) {
		var prior []radioTableModel
		diags.Append(c.Prior.RadioTable.ElementsAs(ctx, &prior, false)...)
		for _, m := range prior {
			before[m.Name.ValueString()], _ = deviceRadioPatch(m)
		}
	}
	at := map[string]int{}
	for _, m := range blocks {
		radio, d := deviceRadioPatch(m)
		diags.Append(d...)
		name := m.Name.ValueString()
		radio, changed := deviceChanged(radio, before[name])
		if name == "" || !changed {
			continue
		}
		radio.Name = ui.Set(name)
		if i, ok := at[name]; ok {
			p.Radios[i] = radio
			continue
		}
		at[name] = len(p.Radios)
		p.Radios = append(p.Radios, radio)
	}
	return diags
}

// deviceRadioPatch leaves out dfs, which the controller discards.
func deviceRadioPatch(m radioTableModel) (ui.DeviceRadioTablePatch, diag.Diagnostics) {
	var p ui.DeviceRadioTablePatch
	putString(&p.Radio, m.Radio)
	putString(&p.Channel, m.Channel)
	putString(&p.TxPower, m.TxPower)
	putString(&p.TxPowerMode, m.TxPowerMode)
	putBool(&p.MinRssiEnabled, m.MinRssiEnabled)
	putBool(&p.HardNoiseFloorEnabled, m.HardNoiseFloorEnabled)
	putBool(&p.LoadbalanceEnabled, m.LoadbalanceEnabled)
	putBool(&p.SensLevelEnabled, m.SensLevelEnabled)
	putBool(&p.VwireEnabled, m.VwireEnabled)
	putInt64(&p.Ht, m.Ht)
	putInt64(&p.MinRssi, m.MinRssi)
	putInt64(&p.AntennaGain, m.AntennaGain)
	putInt64(&p.AntennaID, m.AntennaID)
	putInt64(&p.Maxsta, m.Maxsta)
	putInt64(&p.SensLevel, m.SensLevel)
	return p, sanitizeRadioForUpdate(m.Radio.ValueString(), &p)
}

// sanitizeRadioForUpdate drops values a gateway refuses the whole write over,
// and a floor whose switch is turned off.
func sanitizeRadioForUpdate(radioName string, p *ui.DeviceRadioTablePatch) diag.Diagnostics {
	var diags diag.Diagnostics
	keep := func(field string, member *ui.Opt[int64], off bool, lo, hi int64) {
		v, set := member.Get()
		if !set || !off && v >= lo && v <= hi {
			return
		}
		*member = ui.Opt[int64]{}
		if !off {
			diags.AddWarning(
				"Radio field out of range -- not applied",
				fmt.Sprintf(
					"radio %q: %s=%d is outside the controller's valid range [%d,%d] and was dropped "+
						"from the update (the controller rejects out-of-range values with "+
						"api.err.InvalidPayload). The declared value will not take effect -- adjust it "+
						"to be within range.",
					radioName, field, v, lo, hi,
				),
			)
		}
	}
	minRssi, minRssiSet := p.MinRssiEnabled.Get()
	sensLevel, sensLevelSet := p.SensLevelEnabled.Get()
	keep("min_rssi", &p.MinRssi, minRssiSet && !minRssi, -90, -67)
	keep("maxsta", &p.Maxsta, false, 1, 200)
	keep("sens_level", &p.SensLevel, sensLevelSet && !sensLevel, -90, -50)
	return diags
}

// deviceWriteOutlets writes the configured members of each outlet. An explicit
// empty list resets them all.
func deviceWriteOutlets(ctx context.Context, c deviceChange, p *devicePatch) diag.Diagnostics {
	if c.Config.OutletOverrides.IsUnknown() {
		return nil
	}
	var outlets []outletOverrideModel
	var diags diag.Diagnostics
	var declared []int64
	if !c.Config.OutletOverrides.IsNull() {
		diags = c.Config.OutletOverrides.ElementsAs(ctx, &outlets, false)
		declared = make([]int64, 0, len(outlets))
	}
	before := map[int64]outletOverrideModel{}
	if c.Prior != nil && known(c.Prior.OutletOverrides) {
		var prior []outletOverrideModel
		diags.Append(c.Prior.OutletOverrides.ElementsAs(ctx, &prior, false)...)
		for _, m := range prior {
			before[m.Index.ValueInt64()] = m
		}
	}
	for _, m := range outlets {
		outlet := jsonObject{"index": m.Index.ValueInt64()}
		was, held := before[m.Index.ValueInt64()]
		if known(m.Name) && !m.Name.Equal(was.Name) {
			outlet["name"] = m.Name.ValueString()
		}
		if known(m.RelayState) && !m.RelayState.Equal(was.RelayState) {
			outlet["relay_state"] = m.RelayState.ValueBool()
		}
		if known(m.CycleEnabled) && !m.CycleEnabled.Equal(was.CycleEnabled) {
			outlet["cycle_enabled"] = m.CycleEnabled.ValueBool()
		}
		if !held || len(outlet) > 1 {
			p.Outlets = append(p.Outlets, outlet)
		}
		declared = append(declared, m.Index.ValueInt64())
	}
	if held, _ := ctx.Value(devicePortsContext{}).(*devicePorts); held != nil {
		p.RemovedOutlets = slices.DeleteFunc(held.outlets, func(outlet int64) bool { return slices.Contains(declared, outlet) })
		held.outlets, held.outletsReset = declared, len(p.RemovedOutlets) > 0
	}
	if declared != nil && len(declared) == 0 {
		p.RemovedOutlets, p.OutletOverrides = nil, ui.SetSlice([]ui.DeviceOutletOverrides{})
	}
	return diags
}

// writeDeviceOutlets merges by index: the controller replaces the list, and
// turns on every outlet of a PDU that the list or its relay_state leaves out.
func writeDeviceOutlets(ctx context.Context, client *ui.ApiClient, site, id string, p *devicePatch) error {
	if len(p.Outlets) == 0 && len(p.RemovedOutlets) == 0 {
		return nil
	}
	path := "api/s/" + url.PathEscape(site)
	device, err := storedV1(ctx, client, path+"/stat/device", id)
	if err != nil {
		return err
	}
	stored, _ := device["outlet_overrides"].([]any)
	merged, at := []any{}, map[string]jsonObject{}
	for _, element := range stored {
		outlet, _ := element.(jsonObject)
		index := canonical(outlet["index"])
		at[index] = maps.Clone(outlet)
		if slices.ContainsFunc(p.RemovedOutlets, func(removed int64) bool { return canonical(removed) == index }) {
			// Its relay_state stays: a removal must not switch the outlet on.
			delete(at[index], "name")
			delete(at[index], "cycle_enabled")
		}
		merged = append(merged, at[index])
	}
	for _, outlet := range p.Outlets {
		index := canonical(outlet["index"])
		if at[index] == nil {
			at[index] = jsonObject{}
			merged = append(merged, at[index])
		}
		maps.Copy(at[index], outlet)
	}
	if canonical(merged) == canonical(stored) {
		return nil
	}
	return client.Do(ctx, http.MethodPut, path+"/rest/device/"+url.PathEscape(id),
		map[string]any{"outlet_overrides": merged}, nil)
}

func deviceOutletToObject(ctx context.Context, outlet ui.DeviceOutletOverrides) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, outletOverrideAttrTypes(), outletOverrideModel{
		Index:        types.Int64PointerValue(outlet.Index),
		Name:         util.StringValueOrNull(outlet.Name),
		RelayState:   types.BoolValue(util.OrZero(outlet.RelayState)),
		CycleEnabled: types.BoolValue(util.OrZero(outlet.CycleEnabled)),
	})
}
