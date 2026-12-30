package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const deviceID = "6b088ab956be2b5725b73ba0"

// storedSwitch is an adopted switch whose ports were edited in the UniFi UI.
func storedSwitch(overrides ...any) *wireCollection {
	return &wireCollection{
		path: "/api/s/default/stat/device", writes: "/api/s/default/rest/device", v1: true,
		docs: []map[string]any{{
			"_id": deviceID, "mac": "00:15:6d:00:00:03", "name": "switch", "type": "usw", "model": "USMINI",
			"adopted": true, "state": 1, "config_network": map[string]any{"type": "dhcp"},
			"port_overrides": overrides,
		}},
	}
}

func port(index int, name string) map[string]any {
	return map[string]any{"port_idx": index, "name": name, "poe_mode": "auto"}
}

func portBlock(index int, name string) map[string]any {
	return map[string]any{"index": index, "name": name, "poe_mode": "auto"}
}

func deviceBase() map[string]any {
	return map[string]any{"mac": "00:15:6d:00:00:03", "name": "switch"}
}

func withPorts(blocks ...any) map[string]any {
	return merged(deviceBase(), map[string]any{"port_override": blocks})
}

func (r *wireResource) portNames(t *testing.T) map[string]bool {
	t.Helper()
	var ports []tftypes.Value
	if err := r.attr(t, "port_override").As(&ports); err != nil {
		t.Fatalf("decode port_override: %v", err)
	}
	names := map[string]bool{}
	for _, element := range ports {
		var name string
		if err := members(t, element)["name"].As(&name); err != nil {
			t.Fatalf("decode a port name: %v", err)
		}
		names[name] = true
	}
	return names
}

func requirePorts(t *testing.T, r *wireResource, want ...string) {
	t.Helper()
	got := r.portNames(t)
	for _, name := range want {
		if !got[name] {
			t.Errorf("port_override holds %v, want %q in it", got, name)
		}
	}
	if len(got) != len(want) {
		t.Errorf("port_override holds %v, want %v", got, want)
	}
}

func importedSwitch(t *testing.T, col *wireCollection) (*wireController, *wireResource) {
	t.Helper()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_device")
	r.importID(t, deviceID)
	return c, r
}

// The plan right after an import touches no setting, for a device with overrides
// and one without.
func TestDeviceImportPlansNoSetting(t *testing.T) {
	_, plain := importedSwitch(t, storedSwitch())
	plain.requireOnlyForgetChanges(t, deviceBase())

	_, ports := importedSwitch(t, storedSwitch(port(1, "uplink"), port(2, "printer")))
	requirePorts(t, ports, "uplink", "printer")
	ports.requireOnlyForgetChanges(t, withPorts(portBlock(1, "uplink"), portBlock(2, "printer")))
}

// Until configuration narrows it, an imported device keeps showing every
// override the controller holds.
func TestDeviceImportFollowsTheControllersPorts(t *testing.T) {
	col := storedSwitch(port(1, "uplink"))
	_, r := importedSwitch(t, col)
	for _, want := range [][]string{{"trunk"}, {"trunk", "printer"}, {"trunk"}, {}} {
		overrides := []any{}
		for i, name := range want {
			overrides = append(overrides, port(i+1, name))
		}
		col.docs[0]["port_overrides"] = overrides
		r.refresh(t)
		requirePorts(t, r, want...)
	}
}

// An apply that still covers every override keeps following them.
func TestDeviceImportThenFullConfigKeepsFollowing(t *testing.T) {
	col := storedSwitch(port(1, "uplink"))
	_, r := importedSwitch(t, col)
	config := withPorts(portBlock(1, "trunk"))
	r.apply(t, config)
	r.requireNoChanges(t, config)
	col.docs[0]["port_overrides"] = []any{port(1, "trunk"), port(2, "printer")}
	r.refresh(t)
	requirePorts(t, r, "trunk", "printer")
}

// Someone who declares some ports, or none, gets one update after an import. It
// writes nothing to the others and they stay out of later plans.
func TestDeviceImportThenPartialConfig(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"some ports": withPorts(portBlock(1, "uplink")),
		"no ports":   deviceBase(),
	} {
		t.Run(name, func(t *testing.T) {
			col := storedSwitch(port(1, "uplink"), port(2, "printer"))
			c, r := importedSwitch(t, col)
			r.apply(t, config)
			if stored, _ := col.docs[0]["port_overrides"].([]any); len(stored) != 2 {
				t.Errorf("the controller holds %v, want both ports kept; writes: %v", stored, c.takeWrites())
			}
			r.requireNoChanges(t, config)
		})
	}
}

// State from before imports read the ports carries no record of an import.
// Its owner declared some ports or none, and must not see the rest appear.
func TestDeviceExistingStateGainsNoPorts(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"some ports": withPorts(portBlock(1, "uplink")),
		"no ports":   deviceBase(),
	} {
		t.Run(name, func(t *testing.T) {
			_, r := importedSwitch(t, storedSwitch(port(1, "uplink"), port(2, "printer")))
			r.apply(t, config)
			r.private = nil
			r.requireNoChanges(t, config)
		})
	}
}
