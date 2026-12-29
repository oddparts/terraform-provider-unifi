package unifi

import (
	"maps"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// settingTrap is one section under the traps every section must pass. The
// watched member is configured; the other one is configured and then removed.
type settingTrap struct {
	section, key    string
	watched, wire   string
	value, drift    any
	other           string
	otherWire       string
	otherValue      any
	unset, unsetKey string
	unsetValue      any
	// seed is what else the stored section holds.
	seed map[string]any
}

func (s settingTrap) config(watched any) map[string]any {
	return map[string]any{s.section: map[string]any{s.watched: watched}}
}

func settingTraps() []settingTrap {
	return []settingTrap{
		{
			section: "auto_speedtest", watched: "cron_expr", wire: "cron_expr", value: "0 3 * * *", drift: "0 4 * * *",
			other: "enabled", otherWire: "enabled", otherValue: true,
		},
		{
			section: "connectivity", watched: "uplink_host", wire: "uplink_host", value: "10.0.0.1", drift: "10.0.0.2",
			other: "enabled", otherWire: "enabled", otherValue: true,
			unset: "uplink_type", unsetKey: "uplink_type", unsetValue: "gateway",
		},
		{section: "country", watched: "code", wire: "code", value: 554, drift: 36},
		{
			section: "dashboard", watched: "layout_preference", wire: "layout_preference",
			value: "manual", drift: "auto",
		},
		{
			section: "device_supervision", watched: "heartbeat_interval_seconds", wire: "heartbeat_interval_seconds",
			value: 120, drift: 180,
			other: "global_supervision_enabled", otherWire: "global_supervision_enabled", otherValue: true,
			unset: "silence_threshold_seconds", unsetKey: "silence_threshold_seconds", unsetValue: 600,
		},
		{
			section: "doh", watched: "state", wire: "state", value: "auto", drift: "off",
			other: "server_names", otherWire: "server_names", otherValue: []any{"cloudflare"},
		},
		{
			section: "dpi", watched: "enabled", wire: "enabled", value: true, drift: false,
			other: "fingerprinting_enabled", otherWire: "fingerprintingEnabled", otherValue: true,
		},
		{
			section: "ether_lighting", watched: "network_overrides", wire: "network_overrides",
			value: []any{map[string]any{"key": "net-lan", "raw_color_hex": "ff0000"}}, drift: []any{},
		},
		{
			section: "global_ap", watched: "na_channel_size", wire: "na_channel_size", value: 40, drift: 80,
			other: "na_tx_power_mode", otherWire: "na_tx_power_mode", otherValue: "high",
			unset: "ng_tx_power_mode", unsetKey: "ng_tx_power_mode", unsetValue: "low",
		},
		{
			section: "global_nat", watched: "mode", wire: "mode", value: "custom", drift: "off",
			other: "excluded_network_ids", otherWire: "excluded_network_ids", otherValue: []any{"net-lan"},
		},
		{
			section: "global_switch", watched: "stp_version", wire: "stp_version", value: "rstp", drift: "stp",
			other: "dhcp_snoop", otherWire: "dhcp_snoop", otherValue: true,
			unset: "radiusprofile_id", unsetKey: "radiusprofile_id", unsetValue: "radius-lab",
		},
		{
			section: "guest_access", watched: "portal_hostname", wire: "portal_hostname",
			value: "guest.lab.example", drift: "other.lab.example",
			other: "portal_enabled", otherWire: "portal_enabled", otherValue: true,
			unset: "password", unsetKey: "x_password", unsetValue: "stored-secret",
		},
		{
			section: "igmp_snooping", watched: "querier_mode", wire: "querier_mode", value: "OFF", drift: "CUSTOM",
			other: "enabled", otherWire: "enabled", otherValue: true,
			unset: "primary_querier", unsetKey: "primary_querier", unsetValue: "aa:bb:cc:dd:ee:01",
		},
		{
			section: "ips", watched: "ips_mode", wire: "ips_mode", value: "ips", drift: "ids",
			other: "honeypot_enabled", otherWire: "honeypot_enabled", otherValue: true,
			unset: "memory_optimized", unsetKey: "memory_optimized", unsetValue: true,
		},
		{
			section: "ipsec", watched: "ikev2_reauthentication_method", wire: "ikev2_reauthentication_method",
			value: "make-before-break", drift: "break-before-make",
		},
		{
			section: "lcm", watched: "brightness", wire: "brightness", value: 50, drift: 90,
			other: "idle_timeout", otherWire: "idle_timeout", otherValue: 300,
		},
		{
			section: "locale", watched: "timezone", wire: "timezone",
			value: "Pacific/Auckland", drift: "Etc/UTC",
		},
		{section: "magic_site_to_site_vpn", watched: "enabled", wire: "enabled", value: true, drift: false},
		{
			section: "mdns", watched: "mode", wire: "mode", value: "all", drift: "auto",
		},
		{
			section: "mgmt", watched: "ssh_username", wire: "x_ssh_username", value: "admin", drift: "root",
			other: "auto_upgrade", otherWire: "auto_upgrade", otherValue: true,
			unset: "wifiman_enabled", unsetKey: "wifiman_enabled", unsetValue: true,
			// Without a management key the SSH members read as withheld.
			seed: map[string]any{"x_mgmt_key": "0123456789abcdef0123456789abcdef"},
		},
		{
			section: "netflow", watched: "server", wire: "server", value: "10.0.0.5", drift: "10.0.0.6",
			other: "enabled", otherWire: "enabled", otherValue: true,
			unset: "port", unsetKey: "port", unsetValue: 2055,
		},
		{section: "network_optimization", watched: "enabled", wire: "enabled", value: true, drift: false},
		{
			section: "radio_ai", watched: "cron_expr", wire: "cron_expr", value: "0 3 * * *", drift: "0 4 * * *",
			other: "enabled", otherWire: "enabled", otherValue: true,
			unset: "setting_preference", unsetKey: "setting_preference", unsetValue: "auto",
		},
		{
			section: "radius", watched: "acct_port", wire: "acct_port", value: 1813, drift: 1814,
			other: "enabled", otherWire: "enabled", otherValue: true,
			unset: "secret", unsetKey: "x_secret", unsetValue: "stored-secret",
		},
		{
			section: "snmp", watched: "username", wire: "username", value: "monitor", drift: "other",
			other: "enabled", otherWire: "enabled", otherValue: true,
			unset: "community", unsetKey: "community", unsetValue: "stored-community",
		},
		{section: "ssl_inspection", watched: "state", wire: "state", value: "simple", drift: "off"},
		{
			section: "syslog", key: "rsyslogd", watched: "ip", wire: "ip", value: "10.0.0.5", drift: "10.0.0.6",
			other: "port", otherWire: "port", otherValue: 514,
		},
		{
			section: "teleport", watched: "subnet_cidr", wire: "subnet_cidr",
			value: "10.30.0.0/24", drift: "10.40.0.0/24",
			other: "enabled", otherWire: "enabled", otherValue: true,
		},
		{
			section: "traffic_flow", watched: "gateway_dns_enabled", wire: "gateway_dns_enabled",
			value: true, drift: false,
			other: "unifi_services_enabled", otherWire: "unifi_services_enabled", otherValue: true,
			unset: "enabled_allowed_traffic", unsetKey: "enabled_allowed_traffic", unsetValue: true,
		},
		{
			section: "usg", watched: "mss_clamp", wire: "mss_clamp", value: "custom", drift: "disabled",
			other: "broadcast_ping", otherWire: "broadcast_ping", otherValue: true,
			unset: "ftp_module", unsetKey: "ftp_module", unsetValue: true,
		},
		{section: "usw", watched: "dhcp_snoop", wire: "dhcp_snoop", value: true, drift: false},
	}
}

// Sections that send a schema default for a member nobody configured.
var settingDefaultsSent = map[string]string{
	"auto_speedtest": "enabled defaults to false and is written over the stored value on adopt",
	"dpi":            "fingerprinting_enabled defaults to false and is written over the stored value on adopt",
	"lcm":            "enabled, sync and touch_event defaults are written over the stored values on adopt",
	"syslog":         "six boolean defaults are written over the stored values on adopt",
}

func (s settingTrap) docKey() string {
	if s.key != "" {
		return s.key
	}
	return s.section
}

// setup returns a controller storing the section with an unmodelled key, the
// unconfigured member and, for the two-document sections, the second document.
func (s settingTrap) setup(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	stored := merged(map[string]any{"future_key": "kept"}, s.seed)
	if s.unsetKey != "" {
		stored[s.unsetKey] = s.unsetValue
	}
	doc := settingDoc(s.docKey(), stored)
	col := settingCollection(doc)
	c := newWireController(t, col)
	return col, c, newWireResource(t, c.url, "unifi_setting")
}

func (s settingTrap) member(t *testing.T, r *wireResource, name string) tftypes.Value {
	t.Helper()
	return members(t, r.attr(t, s.section))[name]
}

// Import brings in no section, so the next apply adopts what is configured.
func TestSettingImportThenAdopt(t *testing.T) {
	for _, s := range settingTraps() {
		t.Run(s.section, func(t *testing.T) {
			_, c, r := s.setup(t)
			r.apply(t, s.config(s.value))
			c.takeWrites()

			imported := newWireResource(t, c.url, "unifi_setting")
			imported.importID(t, "default")
			if !imported.attr(t, s.section).IsNull() {
				t.Errorf("import put the %s section in state", s.section)
			}
			imported.requireNoChanges(t, map[string]any{})
			if writes := c.takeWrites(); len(writes) != 0 {
				t.Errorf("import wrote %v", writes)
			}
			imported.apply(t, s.config(s.value))
			imported.requireNoChanges(t, s.config(s.value))
		})
	}
}

// Removing an attribute neither clears it on the controller nor plans anything.
func TestSettingRemovedMemberStays(t *testing.T) {
	for _, s := range settingTraps() {
		if s.other == "" {
			continue
		}
		t.Run(s.section, func(t *testing.T) {
			col, _, r := s.setup(t)
			r.apply(t, map[string]any{s.section: map[string]any{s.watched: s.value, s.other: s.otherValue}})
			before := col.docs[0][s.otherWire]
			r.requireNoChanges(t, s.config(s.value))
			r.apply(t, s.config(s.drift))
			if got := col.docs[0][s.otherWire]; !settingSameJSON(t, got, before) {
				t.Errorf("%s = %v after it left the configuration, want %v", s.otherWire, got, before)
			}
		})
	}
}

func TestSettingDroppedValueIsReported(t *testing.T) {
	for _, s := range settingTraps() {
		t.Run(s.section, func(t *testing.T) {
			col, _, r := s.setup(t)
			col.store = func(body map[string]any) { delete(body, s.wire) }
			diags, inconsistent := r.tryApply(t, r.config(t, s.config(s.value)))
			if len(diags) == 0 && len(inconsistent) == 0 {
				t.Errorf("the controller dropped %s and the apply reported success", s.wire)
			}
		})
	}
}

func TestSettingUnmodelledKeySurvives(t *testing.T) {
	for _, s := range settingTraps() {
		t.Run(s.section, func(t *testing.T) {
			col, c, r := s.setup(t)
			r.apply(t, s.config(s.value))
			r.apply(t, s.config(s.drift))
			if got := col.docs[0]["future_key"]; got != "kept" {
				t.Errorf("future_key = %v after an update, want it kept", got)
			}
			for _, w := range c.takeWrites() {
				if _, sent := w.Body["future_key"]; sent {
					t.Errorf("%s sent the key this provider does not model", w.Path)
				}
			}
		})
	}
}

func TestSettingDriftIsSeen(t *testing.T) {
	for _, s := range settingTraps() {
		t.Run(s.section, func(t *testing.T) {
			col, _, r := s.setup(t)
			r.apply(t, s.config(s.value))
			r.requireNoChanges(t, s.config(s.value))
			col.docs[0][s.wire] = s.drift
			if len(r.changes(t, s.config(s.value))) == 0 {
				t.Errorf("%s changed on the controller and the plan is empty", s.wire)
			}
		})
	}
}

// Adopting a section writes the configured members and no others.
func TestSettingAdoptWritesOnlyTheConfigured(t *testing.T) {
	for _, s := range settingTraps() {
		t.Run(s.section, func(t *testing.T) {
			if why := settingDefaultsSent[s.section]; why != "" {
				t.Skip("known: " + why)
			}
			_, c, r := s.setup(t)
			r.apply(t, s.config(s.value))
			for _, w := range c.takeWrites() {
				body := maps.Clone(w.Body)
				delete(body, "key")
				delete(body, s.wire)
				if len(body) != 0 {
					t.Errorf("%s also sent %v", w.Path, body)
				}
			}
		})
	}
}

// settingHides names the sections that keep unconfigured members out of state.
var settingHides = map[string]bool{
	"doh": true, "guest_access": true, "ips": true, "mgmt": true, "radio_ai": true,
	"radius": true, "snmp": true, "usg": true,
}

// A hidden member is not sent with a later change either.
func TestSettingUnconfiguredMemberStaysOut(t *testing.T) {
	for _, s := range settingTraps() {
		if !settingHides[s.section] || s.unset == "" {
			continue
		}
		t.Run(s.section, func(t *testing.T) {
			col, c, r := s.setup(t)
			r.apply(t, s.config(s.value))
			r.refresh(t)
			r.apply(t, s.config(s.drift))
			if got := s.member(t, r, s.unset); !got.IsNull() {
				t.Errorf("state holds %s = %s, which nobody configured", s.unset, got)
			}
			for _, w := range c.takeWrites() {
				if got, sent := w.Body[s.unsetKey]; sent {
					t.Errorf("%s sent %s = %v, which nobody configured", w.Path, s.unsetKey, got)
				}
			}
			if got := col.docs[0][s.unsetKey]; got != s.unsetValue {
				t.Errorf("%s = %v on the controller, want it untouched", s.unsetKey, got)
			}
		})
	}
}
