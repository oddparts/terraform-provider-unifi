package unifi

import "testing"

// A view-only login is not shown the SSH settings at all, secret or not. They
// keep their values, and a setting it is shown still shows drift.
func TestSettingMgmtViewOnlyRefreshPlansNothing(t *testing.T) {
	col := &wireCollection{
		path: "/api/s/default/get/setting", writes: "/api/s/default/set/setting", v1: true,
		docs: []map[string]any{{
			"_id": deviceID, "key": "mgmt", "x_mgmt_key": "0123456789abcdef0123456789abcdef",
			"x_ssh_username": "admin", "x_ssh_enabled": true, "x_ssh_auth_password_enabled": true,
		}},
	}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_setting")
	config := map[string]any{"mgmt": map[string]any{
		"auto_upgrade": true, "ssh_enabled": true, "ssh_auth_password_enabled": true,
		"ssh_username": "admin", "ssh_password": "correct-horse",
	}}
	r.apply(t, config)
	r.requireNoChanges(t, config)

	col.answer = func(doc map[string]any) {
		for _, name := range []string{
			"x_mgmt_key", "x_ssh_username", "x_ssh_password", "x_ssh_enabled", "x_ssh_auth_password_enabled",
		} {
			delete(doc, name)
		}
	}
	r.requireNoChanges(t, config)

	col.docs[0]["auto_upgrade"] = false
	if len(r.changes(t, config)) == 0 {
		t.Error("auto_upgrade changed on the controller and the plan is empty")
	}

	col.answer = nil
	col.docs[0]["auto_upgrade"], col.docs[0]["x_ssh_enabled"] = true, false
	if len(r.changes(t, config)) == 0 {
		t.Error("ssh_enabled changed on the controller and an administrator's plan is empty")
	}
}

func TestSettingMgmtWire(t *testing.T) {
	col := settingCollection(settingDoc("mgmt", map[string]any{
		"x_mgmt_key": "0123456789abcdef0123456789abcdef", "x_ssh_username": "stored",
	}))
	key := func(name, material string) map[string]any {
		return map[string]any{"name": name, "type": "ssh-ed25519", "key": material, "comment": name + "@lab.example"}
	}
	first, second := key("alice", "AAAAC3first"), key("bob", "AAAAC3second")
	all := map[string]any{
		"advanced_feature_enabled": true, "auto_upgrade": true, "auto_upgrade_hour": 3,
		"debug_tools_enabled": true, "direct_connect_enabled": true, "ssh_auth_password_enabled": true,
		"ssh_enabled": true, "ssh_keys": []any{first}, "ssh_password": "correct-horse",
		"ssh_username": "admin", "unifi_idp_enabled": true, "wifiman_enabled": true,
	}
	with := func(keys ...any) map[string]any {
		return merged(all, map[string]any{"ssh_keys": append([]any{}, keys...)})
	}
	requireSettingWire(t, "mgmt", col, []wireStep{
		{"adopt the section with one member", map[string]any{"auto_upgrade": true}},
		{"change it", map[string]any{"auto_upgrade": false}},
		{"set every member", all},
		{"add an SSH key", with(first, second)},
		{"change an SSH key", with(key("alice", "AAAAC3rotated"), second)},
		{"SSH key with only the required members", with(map[string]any{"name": "carol", "type": "ssh-rsa"})},
		{"remove an SSH key", with(second)},
		// ssh_password and ssh_username reject an empty string; an empty ssh_keys
		// is in TestSettingZeroValueIsKept.
		{"every zero value", map[string]any{
			"advanced_feature_enabled": false, "auto_upgrade": false, "auto_upgrade_hour": 0,
			"debug_tools_enabled": false, "direct_connect_enabled": false,
			"ssh_auth_password_enabled": false, "ssh_enabled": false,
			"unifi_idp_enabled": false, "wifiman_enabled": false,
		}},
	})
}
