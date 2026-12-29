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
