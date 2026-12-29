package unifi

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// deviceUpdateClient serves one switch and stores what is written to it.
func deviceUpdateClient(t *testing.T) *Client {
	t.Helper()
	device := map[string]any{
		"_id": "dev1", "mac": "00:11:22:33:44:55", "type": "usw", "adopted": true, "state": 1,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(req.URL.Path, "/status") {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
			return
		}
		if req.Method == http.MethodPut {
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			maps.Copy(device, body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"meta": map[string]any{"rc": "ok"}, "data": []any{device},
		})
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return &Client{ApiClient: api, Site: "default"}
}

// deviceBlock is a nested object with every member null except the named ones.
func deviceBlock(t *testing.T, attrTypes map[string]attr.Type, set map[string]attr.Value) attr.Value {
	t.Helper()
	ctx := context.Background()
	values := make(map[string]attr.Value, len(attrTypes))
	for name, typ := range attrTypes {
		null, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(typ.TerraformType(ctx), nil))
		if err != nil {
			t.Fatalf("null %s: %v", name, err)
		}
		values[name] = null
	}
	maps.Copy(values, set)
	return types.ObjectValueMust(attrTypes, values)
}

// TestDeviceUpdateReturnsThePlannedNestedBlocks: an update's result, and the
// refresh after it, must hold what the plan says, not the old state's blocks.
func TestDeviceUpdateReturnsThePlannedNestedBlocks(t *testing.T) {
	ctx := context.Background()
	ports := func(blocks ...map[string]attr.Value) attr.Value {
		values := []attr.Value{}
		for _, set := range blocks {
			set["op_mode"] = types.StringValue("switch")
			values = append(values, deviceBlock(t, portOverrideAttrTypes(), set))
		}
		return types.SetValueMust(types.ObjectType{AttrTypes: portOverrideAttrTypes()}, values)
	}
	port := func(index int64, name, profile string) map[string]attr.Value {
		set := map[string]attr.Value{"index": types.Int64Value(index), "name": types.StringValue(name)}
		if profile != "" {
			set["port_profile_id"] = types.StringValue(profile)
		}
		return set
	}
	radios := func(channel string) attr.Value {
		return types.ListValueMust(types.ObjectType{AttrTypes: radioTableAttrTypes()}, []attr.Value{
			deviceBlock(t, radioTableAttrTypes(), map[string]attr.Value{
				"name":    types.StringValue("wifi0"),
				"channel": types.StringValue(channel),
				"dfs":     types.BoolValue(false),
			}),
		})
	}

	r := newDeviceKitResource()
	r.Configure(ctx, fwresource.ConfigureRequest{ProviderData: deviceUpdateClient(t)},
		&fwresource.ConfigureResponse{})
	schemaResp := &fwresource.SchemaResponse{}
	r.Schema(ctx, fwresource.SchemaRequest{}, schemaResp)
	identityResp := &fwresource.IdentitySchemaResponse{}
	r.IdentitySchema(ctx, fwresource.IdentitySchemaRequest{}, identityResp)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	for name, value := range map[string]attr.Value{
		"id":            types.StringValue("dev1"),
		"site":          types.StringValue("default"),
		"mac":           types.StringValue("00:11:22:33:44:55"),
		"port_override": ports(),
	} {
		if diags := state.SetAttribute(ctx, path.Root(name), value); diags.HasError() {
			t.Fatalf("set %s: %v", name, diags)
		}
	}

	// Each step's plan starts from the state the step before it left.
	for _, step := range []struct {
		name, attribute string
		planned         attr.Value
	}{
		{"add a port", "port_override", ports(port(1, "one", "prof-a"))},
		{"add a second port", "port_override", ports(port(1, "one", "prof-a"), port(2, "two", ""))},
		{"edit a port", "port_override", ports(port(1, "renamed", "prof-b"), port(2, "two", ""))},
		{"remove a member", "port_override", ports(port(1, "renamed", ""), port(2, "two", ""))},
		{"remove a port", "port_override", ports(port(1, "renamed", ""))},
		{"add a radio", "radio_table", radios("36")},
		{"edit a radio", "radio_table", radios("44")},
	} {
		plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw.Copy()}
		if diags := plan.SetAttribute(ctx, path.Root(step.attribute), step.planned); diags.HasError() {
			t.Fatalf("%s: set the plan: %v", step.name, diags)
		}

		identity := tfsdk.ResourceIdentity{Schema: identityResp.IdentitySchema}
		identity.Raw = tftypes.NewValue(identityResp.IdentitySchema.Type().TerraformType(ctx), nil)
		updated := &fwresource.UpdateResponse{State: state, Identity: &identity}
		// The outlets in the plan are computed, not configured.
		config := tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw.Copy()}
		if diags := config.SetAttribute(ctx, path.Root("outlet_overrides"),
			types.ListNull(types.ObjectType{AttrTypes: outletOverrideAttrTypes()})); diags.HasError() {
			t.Fatalf("%s: set the configuration: %v", step.name, diags)
		}
		r.Update(ctx, fwresource.UpdateRequest{
			State: state, Plan: plan, Config: tfsdk.Config(config),
		}, updated)
		if updated.Diagnostics.HasError() {
			t.Fatalf("%s: Update: %v", step.name, updated.Diagnostics)
		}
		read := &fwresource.ReadResponse{State: updated.State, Identity: &identity}
		r.Read(ctx, fwresource.ReadRequest{State: updated.State}, read)
		if read.Diagnostics.HasError() {
			t.Fatalf("%s: Read: %v", step.name, read.Diagnostics)
		}

		for after, got := range map[string]tfsdk.State{"apply": updated.State, "refresh": read.State} {
			var value attr.Value
			if diags := got.GetAttribute(ctx, path.Root(step.attribute), &value); diags.HasError() {
				t.Fatalf("%s: read %s: %v", step.name, step.attribute, diags)
			}
			if !value.Equal(step.planned) {
				t.Errorf("%s: after %s %s = %v, want %v",
					step.name, after, step.attribute, value, step.planned)
			}
		}
		state = read.State
	}
}
