package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// A list of ports, outlets or radios goes to the controller as a whole. Someone
// edits one entry after the plan, and the apply changes another member.
func TestDeviceEntryEditedBetweenPlanAndApplySurvives(t *testing.T) {
	ports := func(first map[string]any) map[string]any {
		return deviceDeclaring(first, map[string]any{"index": 2, "name": "printer", "poe_mode": "auto"})
	}
	outlets := func(first string) map[string]any {
		return deviceWith(map[string]any{"outlet_overrides": []any{deviceOutlet(1, first, true), deviceOutlet(2, "lamp", true)}})
	}
	radios := func(ht int) map[string]any {
		return deviceRadios(
			map[string]any{"name": "wifi0", "channel": "6", "ht": ht},
			map[string]any{"name": "wifi1", "channel": "40", "tx_power_mode": "high"})
	}
	port := map[string]any{"index": 1, "name": "uplink", "poe_mode": "auto", "dot1x_idle_timeout": "5m0s"}
	tagged := merged(port, map[string]any{"tagged_networkconf_ids": []any{deviceNetwork}})
	seconds := map[string]any{"dot1x_idle_timeout": "300s"} // the controller's 5m0s
	for name, tc := range map[string]struct {
		start         func() []*wireCollection
		before, after map[string]any
		list          string
		entry         int
		member        string
		edit          any
		attribute     string
	}{
		"a port, while the device is renamed": {
			func() []*wireCollection {
				return append(deviceSwitch(), &wireCollection{
					path: "/api/s/default/rest/networkconf", v1: true,
					docs: []map[string]any{{"_id": deviceNetwork, "name": "corp", "purpose": "corporate", "vlan": 10, "vlan_enabled": true}},
				})
			},
			ports(tagged), merged(ports(tagged), map[string]any{"name": "core"}),
			"port_overrides", 0, "name", "theirs", "port_override",
		},
		"another port": {
			deviceSwitch, ports(port), ports(merged(port, map[string]any{"name": "core"})),
			"port_overrides", 1, "poe_mode", "off", "port_override",
		},
		"the same port": {
			deviceSwitch, ports(merged(port, seconds)), ports(merged(port, merged(seconds, map[string]any{"name": "core"}))),
			"port_overrides", 0, "poe_mode", "off", "port_override",
		},
		"another outlet": {
			deviceSwitch, outlets("modem"), outlets("router"), "outlet_overrides", 1, "relay_state", false, "relay_state",
		},
		"the same outlet": {
			deviceSwitch, outlets("modem"), outlets("router"), "outlet_overrides", 0, "relay_state", false, "relay_state",
		},
		"another radio":  {deviceAP, radios(20), radios(40), "radio_table", 1, "channel", "44", "channel"},
		"the same radio": {deviceAP, radios(20), radios(40), "radio_table", 0, "channel", "11", "channel"},
	} {
		t.Run(name, func(t *testing.T) {
			col, _, r := wireFixture{"unifi_device", tc.start, tc.before}.apply(t)
			stored := func() map[string]any {
				list, _ := col.docs[0][tc.list].([]any)
				entry, _ := list[tc.entry].(map[string]any)
				return entry
			}
			r.afterPlan = func() { stored()[tc.member] = tc.edit }
			diags, problems := r.tryApply(t, r.config(t, tc.after))
			r.afterPlan = nil
			if text := protoErrorText(diags); text != "" || len(problems) > 0 {
				t.Fatalf("the apply answers %s and %v", text, problems)
			}
			if len(diags) != 1 || diags[0].Severity != tfprotov6.DiagnosticSeverityWarning {
				t.Errorf("the apply answers %v, want one warning about the edit", diags)
			}
			if got := stored()[tc.member]; got != tc.edit {
				t.Errorf("%s = %v, want the %v set after the plan", tc.member, got, tc.edit)
			}
			requireChangeOf(t, r.changes(t, tc.after), tc.attribute)
			r.apply(t, tc.after)
			r.requireNoChanges(t, tc.after)
		})
	}
}
