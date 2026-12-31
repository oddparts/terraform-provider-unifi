package unifi

import (
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// taggedCollections is a switch whose port 2 has a native network set in the UI,
// on a site with the networks of portProfileNetworks.
func taggedCollections() []*wireCollection {
	return []*wireCollection{
		storedSwitch(merged(port(2, "printer"), map[string]any{"native_networkconf_id": portProfileIoT})),
		portProfileNetworks(),
	}
}

func taggedSwitch(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	collections := taggedCollections()
	c := newWireController(t, collections...)
	return collections[0], c, newWireResource(t, c.url, "unifi_device")
}

func taggedPort(index int, extra map[string]any) map[string]any {
	return merged(map[string]any{"index": index}, extra)
}

func tagging(ids ...any) map[string]any {
	return map[string]any{"tagged_networkconf_ids": append([]any{}, ids...)}
}

func storedPort(t *testing.T, col *wireCollection) map[string]any {
	t.Helper()
	ports, _ := col.docs[0]["port_overrides"].([]any)
	for _, element := range ports {
		if stored, _ := element.(map[string]any); canonical(stored["port_idx"]) == canonical(float64(1)) {
			return stored
		}
	}
	t.Fatalf("the controller holds no override for port 1: %v", ports)
	return nil
}

func deviceVLANScenarios() map[string]wireScenario {
	return map[string]wireScenario{"device_port_vlans": {steps: []wireStep{
		{"one tagged network", withPorts(taggedPort(1, tagging(portProfileOffice)))},
		{"two, and the stored native network is not excluded", withPorts(taggedPort(2, tagging(portProfileOffice, portProfileGuest)))},
		{"the native network given here", withPorts(taggedPort(2, merged(tagging(portProfileOffice),
			map[string]any{"native_networkconf_id": portProfileGuest})))},
		{"no tagged network", withPorts(taggedPort(1, tagging()), taggedPort(2, tagging()))},
		{"agreeing mode and forward", withPorts(taggedPort(1, merged(tagging(portProfileGuest),
			map[string]any{"tagged_vlan_mgmt": "custom", "forward": "customize"})))},
		{"the list removed", withPorts(taggedPort(1, map[string]any{"name": "uplink"}))},
	}}}
}

// A change in the UI, or a network made later, leaves the port carrying other
// networks than declared until the next apply.
func TestDevicePortTaggedNetworksDrift(t *testing.T) {
	col, c, r := taggedSwitch(t)
	config := withPorts(taggedPort(1, tagging(portProfileOffice)))
	r.apply(t, config)
	r.requireNoChanges(t, config)

	stored := storedPort(t, col)
	stored["tagged_vlan_mgmt"] = "auto"
	requireChangeOf(t, r.changes(t, config), "port_override")
	r.apply(t, config)
	r.requireNoChanges(t, config)

	added := "0000000000000000000000a9"
	c.collections[1].docs = append(c.collections[1].docs, map[string]any{
		"_id": added, "name": "lab", "purpose": "corporate", "vlan": 40, "vlan_enabled": true,
	})
	requireChangeOf(t, r.changes(t, config), "port_override")
	r.apply(t, config)
	r.requireNoChanges(t, config)
	excluded, _ := storedPort(t, col)["excluded_networkconf_ids"].([]any)
	if !slices.Contains(excluded, any(added)) {
		t.Errorf("the port excludes %v, want %s among them", excluded, added)
	}
}

// An import reads the stored form, so configuration generated from it has no
// conflict; declaring the list instead then settles.
func TestDevicePortTaggedNetworksAfterImport(t *testing.T) {
	col := storedSwitch(merged(port(1, "uplink"), map[string]any{
		"tagged_vlan_mgmt": "custom", "forward": "customize", "excluded_networkconf_ids": []any{portProfileGuest, portProfileIoT},
	}))
	c := newWireController(t, col, portProfileNetworks())
	r := newWireResource(t, c.url, "unifi_device")
	r.importID(t, deviceID)
	r.requireOnlyForgetChanges(t, withPorts(merged(portBlock(1, "uplink"), map[string]any{
		"tagged_vlan_mgmt": "custom", "forward": "customize", "excluded_networkconf_ids": []any{portProfileGuest, portProfileIoT},
	})))

	config := withPorts(merged(portBlock(1, "uplink"), tagging(portProfileOffice)))
	r.apply(t, config)
	r.requireNoChanges(t, config)
	// State still follows every override, as this configuration covers them all.
	stored, _ := col.docs[0]["port_overrides"].([]any)
	col.docs[0]["port_overrides"] = append(stored, port(3, "new"))
	requireChangeOf(t, r.changes(t, config), "port_override")
}

// Someone edits the port in the UI between the plan and an apply that changes its
// list: the mode, forward and exclusions are written together over theirs.
func TestDevicePortTaggedNetworksEditedAfterPlan(t *testing.T) {
	col, _, r := taggedSwitch(t)
	r.apply(t, withPorts(taggedPort(1, tagging(portProfileOffice))))

	r.afterPlan = func() {
		stored := storedPort(t, col)
		stored["tagged_vlan_mgmt"], stored["forward"] = "auto", "all"
		delete(stored, "excluded_networkconf_ids")
	}
	config := withPorts(taggedPort(1, tagging(portProfileGuest)))
	r.apply(t, config)
	r.afterPlan = nil
	stored := storedPort(t, col)
	want := []any{portProfileOffice, portProfileIoT}
	if stored["tagged_vlan_mgmt"] != "custom" || stored["forward"] != "customize" ||
		!settingSameJSON(t, stored["excluded_networkconf_ids"], want) {
		t.Errorf("the port holds %v, want custom leaving out %v", stored, want)
	}
	r.requireNoChanges(t, config)
}

// The native network is never tagged, and an unknown one cannot be.
func TestDevicePortTaggedNetworksRefusals(t *testing.T) {
	for name, id := range map[string]string{"the native network": portProfileIoT, "no such network": "5f0000000000000000000001"} {
		t.Run(name, func(t *testing.T) {
			_, c, r := taggedSwitch(t)
			diags, _ := r.tryApply(t, r.config(t, withPorts(taggedPort(2, tagging(id)))))
			requireRefusal(t, diags, "not eligible tagged networks")
			for _, write := range c.takeWrites() {
				if strings.Contains(write.Path, "/rest/device") {
					t.Errorf("wrote %v", write)
				}
			}
		})
	}
}

func requireRefusal(t *testing.T, diags []*tfprotov6.Diagnostic, want string) {
	t.Helper()
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError && strings.Contains(d.Detail, want) {
			return
		}
	}
	t.Errorf("no error says %q: %v", want, diags)
}
