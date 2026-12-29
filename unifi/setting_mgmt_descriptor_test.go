package unifi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestMgmtAfterReceive ports the two assertions of the deleted
// TestMgmtNewFields that still apply once mgmt is served through
// mgmtAfterReceive rather than mgmtSettingToModel: ssh_password is restored
// from the plan/prior regardless of what the controller reports (it never
// echoes plaintext), and an attribute the plan never set comes back null
// rather than the controller's live value, so an unmanaged mgmt attribute
// never drifts. See setting_resource_test.go for what did NOT port.
func TestMgmtAfterReceive(t *testing.T) {
	sdk := &settings.Mgmt{MgmtKey: "shown to an administrator"}
	model := &settingMgmtModel{
		AutoUpgrade: types.BoolValue(true), // read off the wire below
		SSHUsername: types.StringValue("controller-reported"),
	}
	prior := settingMgmtModel{
		SSHUsername: types.StringValue("admin"),
		SSHPassword: types.StringValue("s3cret"),
		AutoUpgrade: types.BoolValue(true), // configured, so it survives
		// WifimanEnabled left null: unconfigured.
	}
	// model's fields start as whatever ToModel would have decoded straight
	// off the wire, before AfterReceive applies the plan-conditioned nulls.
	model.SSHUsername = types.StringValue("controller-reported")
	model.SSHPassword = types.StringValue("controller-hash-not-plaintext")
	model.WifimanEnabled = types.BoolValue(true)

	diags := mgmtAfterReceive(context.Background(), sdk, model, prior)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}

	if model.SSHPassword.ValueString() != "s3cret" {
		t.Errorf("ssh_password = %q, want the prior/plan value %q restored",
			model.SSHPassword.ValueString(), "s3cret")
	}
	if model.SSHUsername.ValueString() != "controller-reported" {
		t.Errorf("ssh_username = %v, want the controller's value kept (configured in prior)",
			model.SSHUsername)
	}
	if !model.AutoUpgrade.Equal(types.BoolValue(true)) {
		t.Errorf("auto_upgrade = %v, want true (configured in prior)", model.AutoUpgrade)
	}
	if !model.WifimanEnabled.IsNull() {
		t.Errorf("wifiman_enabled = %v, want null (unconfigured in prior, so it must not drift)",
			model.WifimanEnabled)
	}
}

// TestMgmtSSHUsernameEmptyReadIsNulledEvenWhenConfigured supersedes what was
// TestMgmtSSHUsernameEmptyReadStaysEmptyWhenConfigured: that test pinned
// Elide: KeepZero for ssh_username on the grounds that "the schema declares
// ssh_username Optional+Computed with no validator rejecting an empty
// string, so the schema's own contract says an empty read is a value, not
// an absence" (settings-validator-derivation, Task 2). ssh_username's
// x_ssh_username now carries an SDK-derived RegexMatches
// (`^[_A-Za-z0-9][-_.A-Za-z0-9]{0,29}$`) that rejects "", so that premise no
// longer holds and ElideProblems now requires NullZero instead: keeping ""
// as a value here would mean a practitioner can never write config that
// matches a live "" state, since attempting to literally configure
// ssh_username = "" is exactly what the new validator refuses -- a
// permanent, unacknowledgeable diff. Both steps of the read path are
// exercised, in order: Spec.ToModel (the Field's own Elide) and then
// mgmtAfterReceive (the plan-conditioned check) -- mgmtAfterReceive's own
// null-if-unconfigured branch does not fire here (prior IS configured), so
// this also confirms ToModel's null survives it rather than being
// resurrected.
func TestMgmtSSHUsernameEmptyReadIsNulledEvenWhenConfigured(t *testing.T) {
	ctx := context.Background()
	spec := mgmtKitSpec()
	sdk := &settings.Mgmt{MgmtKey: "shown to an administrator", SSHUsername: ""}

	var model settingMgmtModel
	if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if !model.SSHUsername.IsNull() {
		t.Fatalf("ssh_username = %q after ToModel, want null (Elide: NullZero) -- the "+
			"schema's own RegexMatches now rejects an empty string, so a live \"\" read "+
			"must be represented as an absence, not a value", model.SSHUsername.ValueString())
	}

	// prior is configured (non-null) -- the practitioner DID manage
	// ssh_username, they just happen to be reading back a live "".
	prior := settingMgmtModel{SSHUsername: types.StringValue("admin")}
	if diags := mgmtAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
		t.Fatalf("mgmtAfterReceive: %v", diags)
	}
	if !model.SSHUsername.IsNull() {
		t.Errorf("ssh_username = %q after mgmtAfterReceive, want null -- mgmtAfterReceive's "+
			"own null-if-unconfigured branch does not fire for a configured prior, so it must "+
			"not have resurrected ToModel's null", model.SSHUsername.ValueString())
	}
}

// TestMgmtBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey is the unit half
// of the spike's measured gate (the acceptance half is
// TestAccSettingResource_mgmtMaskedWriteLeavesSiblingsAlone). It runs
// mgmtKitBackend's UpdateFields closure -- the same one Configure wires into
// the live resource -- against an httptest server that keeps the raw,
// undecoded PUT body, and asserts it carries exactly the field the mask
// named plus "key": no force-emitted sibling (led_enabled and every other
// unmodelled settings.Mgmt member), which is what makes the masked write
// different from the old whole-document UpdateSetting.
func TestMgmtBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey(t *testing.T) {
	var body map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/proxy/network/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
			return
		}
		raw, _ := io.ReadAll(req.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("the provider sent a body that is not an object: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(append(append([]byte(`{"data":[`), raw...), []byte(`]}`)...))
	}))
	t.Cleanup(server.Close)

	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	backend := mgmtKitBackend(api)
	sdk := &settings.Mgmt{SSHEnabled: true}
	if _, err := backend.UpdateFields(context.Background(), "default", sdk, "x_ssh_enabled"); err != nil {
		t.Fatalf("UpdateFields: %v", err)
	}

	want := map[string]bool{"key": true, "x_ssh_enabled": true}
	if len(body) != len(want) {
		t.Fatalf("PUT body has %d key(s) %v, want exactly %v", len(body), keysOf(body), want)
	}
	for name := range want {
		if _, ok := body[name]; !ok {
			t.Errorf("PUT body is missing %q; got %v", name, keysOf(body))
		}
	}
	// led_enabled has no omitempty on settings.Mgmt -- an unmasked encode
	// would always carry it. Its absence here is the assertion this test
	// exists for.
	if _, ok := body["led_enabled"]; ok {
		t.Error(`PUT body carries "led_enabled", which the mask never named; ` +
			"the masked write is supposed to leave it out")
	}
}

func keysOf(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// TestMgmtNestedSchemaHasExactlyItsAttributes guards mgmtNestedSchema's type
// assertion against a generator regression: "mgmt" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestMgmtNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["mgmt"]; !ok {
		t.Fatal(`the generated setting schema has no "mgmt" attribute`)
	}
	nested := mgmtNestedSchema(ctx)
	if len(nested.Attributes) != 12 {
		t.Errorf("mgmt has %d attribute(s), want 12; update mgmtKitSpec and this count together",
			len(nested.Attributes))
	}
}
