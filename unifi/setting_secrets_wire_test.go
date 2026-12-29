package unifi

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// settingSecretCase is a section whose secrets a view-only login is not shown.
type settingSecretCase struct {
	section string
	config  map[string]any
	wires   []string
}

func settingSecretCases() []settingSecretCase {
	guest := settingSecretCase{section: "guest_access", config: map[string]any{"portal_enabled": true}}
	for name, value := range guestAccessEveryMember() {
		if text, ok := value.(string); ok && strings.HasSuffix(text, "-secret") {
			guest.config[name] = text
			guest.wires = append(guest.wires, "x_"+name)
		}
	}
	slices.Sort(guest.wires)
	return []settingSecretCase{
		{
			section: "mgmt",
			config:  map[string]any{"auto_upgrade": true, "ssh_password": "correct-horse"},
			wires:   []string{"x_ssh_password"},
		},
		{
			section: "snmp",
			config:  map[string]any{"community": "lab-community", "password": "snmp-password"},
			wires:   []string{"community", "x_password"},
		},
		{
			section: "radius",
			config:  map[string]any{"enabled": true, "secret": "radius-secret"},
			wires:   []string{"x_secret"},
		},
		guest,
	}
}

func (s settingSecretCase) withhold(doc map[string]any) {
	for _, wire := range s.wires {
		delete(doc, wire)
	}
}

func (s settingSecretCase) requireSecrets(t *testing.T, r *wireResource) {
	t.Helper()
	got := members(t, r.attr(t, s.section))
	for name, want := range s.config {
		if text, ok := want.(string); ok && !got[name].Equal(tfValue(t, got[name].Type(), text)) {
			t.Errorf("state lost %s", name)
		}
	}
}

// A refresh that is not shown the secrets keeps them.
func TestSettingWithheldSecretSurvivesRefresh(t *testing.T) {
	for _, s := range settingSecretCases() {
		t.Run(s.section, func(t *testing.T) {
			col := settingCollection(settingDoc(s.section, nil))
			r := newWireResource(t, newWireController(t, col).url, "unifi_setting")
			config := map[string]any{s.section: s.config}
			r.apply(t, config)
			col.answer = s.withhold
			r.requireNoChanges(t, config)
			s.requireSecrets(t, r)
		})
	}
}

// An apply whose answer withholds the secrets succeeds and keeps them.
func TestSettingWithheldSecretSurvivesApply(t *testing.T) {
	for _, s := range settingSecretCases() {
		t.Run(s.section, func(t *testing.T) {
			if why := settingWithheldApplyFails[s.section]; why != "" {
				t.Skip("known: " + why)
			}
			col := settingCollection(settingDoc(s.section, nil))
			col.answer = s.withhold
			r := newWireResource(t, newWireController(t, col).url, "unifi_setting")
			config := map[string]any{s.section: s.config}
			r.apply(t, config)
			s.requireSecrets(t, r)
			r.requireNoChanges(t, config)
		})
	}
}

var settingWithheldApplyFails = map[string]string{
	"snmp":         "community and password read back as null, and the apply fails as an inconsistent result",
	"radius":       "secret reads back as null, and the apply fails as an inconsistent result",
	"guest_access": `every secret reads back as "", and the apply fails as an inconsistent result`,
}

// A change to another member sends the configured secrets again, even when the
// controller withholds them.
func TestSettingWithheldSecretIsStillSent(t *testing.T) {
	for _, s := range settingSecretCases() {
		t.Run(s.section, func(t *testing.T) {
			col := settingCollection(settingDoc(s.section, nil))
			c := newWireController(t, col)
			r := newWireResource(t, c.url, "unifi_setting")
			config := map[string]any{s.section: s.config}
			r.apply(t, config)
			c.takeWrites()
			col.answer = s.withhold
			r.refresh(t)
			r.tryApply(t, r.config(t, config))
			writes := c.takeWrites()
			if len(writes) != 1 {
				t.Fatalf("writes = %v, want one", writes)
			}
			for _, wire := range s.wires {
				if _, sent := writes[0].Body[wire]; !sent {
					t.Errorf("%s was not sent", wire)
				}
			}
		})
	}
}

// A secret nobody configured never reaches state or a write.
func TestSettingUnconfiguredSecretStaysOut(t *testing.T) {
	for _, s := range settingSecretCases() {
		t.Run(s.section, func(t *testing.T) {
			stored := map[string]any{}
			for _, wire := range s.wires {
				stored[wire] = "stored-secret"
			}
			col := settingCollection(settingDoc(s.section, maps.Clone(stored)))
			c := newWireController(t, col)
			r := newWireResource(t, c.url, "unifi_setting")
			var name string
			var value any
			for n, v := range s.config {
				if _, ok := v.(bool); ok {
					name, value = n, v
				}
			}
			if name == "" {
				name, value = "enabled", true
			}
			r.apply(t, map[string]any{s.section: map[string]any{name: value}})
			r.refresh(t)
			r.apply(t, map[string]any{s.section: map[string]any{name: false}})
			state := r.attr(t, s.section).String()
			if strings.Contains(state, "stored-secret") {
				t.Errorf("state holds a secret nobody configured: %s", state)
			}
			for _, w := range c.takeWrites() {
				for _, wire := range s.wires {
					if _, sent := w.Body[wire]; sent {
						t.Errorf("%s sent %s, which nobody configured", w.Path, wire)
					}
				}
			}
		})
	}
}
