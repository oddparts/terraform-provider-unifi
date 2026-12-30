package unifi

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// deviceValidateConfigFor builds a tfsdk.Config carrying only a
// port_override block -- every other device attribute is left absent and
// reads back null, the same SetAttribute-onto-a-null-raw approach
// syslogValidateConfigFor (setting_syslog_validate_test.go) uses.
// portOverride may be a null Set, standing in for a config with no
// port_override block declared at all.
func deviceValidateConfigFor(
	t *testing.T, ctx context.Context, schema fwresource.SchemaResponse, portOverride types.Set,
) tfsdk.Config {
	t.Helper()
	schemaType := schema.Schema.Type().TerraformType(ctx)
	staging := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schemaType, nil)}
	if diags := staging.SetAttribute(ctx, path.Root("port_override"), portOverride); diags.HasError() {
		t.Fatalf("staging the port_override attribute: %v", diags)
	}
	return tfsdk.Config{Schema: schema.Schema, Raw: staging.Raw}
}

// A port's tagged list stands for its mode, forward and exclusions, so any of
// those that says otherwise is refused at plan time.
func TestDeviceValidateConfigTaggedNetworkIDs(t *testing.T) {
	ctx := context.Background()
	r := newDeviceKitResource()
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("build the schema: %v", schemaResp.Diagnostics)
	}

	set := func(ids ...string) types.Set {
		values := []attr.Value{}
		for _, id := range ids {
			values = append(values, types.StringValue(id))
		}
		return types.SetValueMust(types.StringType, values)
	}
	one, none, unknown := set("net-1"), set(), types.SetUnknown(types.StringType)

	for name, tt := range map[string]struct {
		tagged        types.Set
		mode, forward string
		excluded      types.Set
		want          string
	}{
		"list alone":                 {tagged: one},
		"agreeing mode and forward":  {tagged: one, mode: "custom", forward: "customize"},
		"empty and agreeing":         {tagged: none, mode: "block_all", forward: "native"},
		"unknown list":               {tagged: unknown, mode: "custom"},
		"exclusions too":             {tagged: one, excluded: set("net-2"), want: "cannot both be configured"},
		"empty exclusions too":       {tagged: none, excluded: none, want: "cannot both be configured"},
		"unknown list, exclusions":   {tagged: unknown, excluded: none, want: "cannot both be configured"},
		"another mode":               {tagged: one, mode: "auto", want: `tagged_vlan_mgmt must be "custom"`},
		"custom with an empty list":  {tagged: none, mode: "custom", want: `tagged_vlan_mgmt must be "block_all"`},
		"another forward":            {tagged: one, forward: "all", want: `forward must be "customize"`},
		"no list, mode and excluded": {mode: "auto", excluded: one},
	} {
		t.Run(name, func(t *testing.T) {
			port := map[string]attr.Value{"index": types.Int64Value(3)}
			if tt.tagged.ElementType(ctx) != nil {
				port["tagged_networkconf_ids"] = tt.tagged
			}
			if tt.excluded.ElementType(ctx) != nil {
				port["excluded_networkconf_ids"] = tt.excluded
			}
			if tt.mode != "" {
				port["tagged_vlan_mgmt"] = types.StringValue(tt.mode)
			}
			if tt.forward != "" {
				port["forward"] = types.StringValue(tt.forward)
			}
			resp := &fwresource.ValidateConfigResponse{}
			r.ValidateConfig(ctx, fwresource.ValidateConfigRequest{
				Config: deviceValidateConfigFor(t, ctx, schemaResp, portOverrideSetWith(t, port)),
			}, resp)
			if len(resp.Diagnostics.Warnings()) > 0 {
				t.Errorf("warnings: %v", resp.Diagnostics.Warnings())
			}
			var details []string
			for _, d := range resp.Diagnostics.Errors() {
				details = append(details, d.Detail())
			}
			got := strings.Join(details, "\n")
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("errors %q, want %q", got, tt.want)
			}
			if tt.want != "" && !strings.Contains(got, "port_override index 3") {
				t.Errorf("error does not name the port: %q", got)
			}
		})
	}
}

func TestDeviceDFSWarns(t *testing.T) {
	r := newWireResource(t, newWireController(t).url, "unifi_device")
	for want, radio := range map[int]map[string]any{
		0: {"name": "wifi1"}, 1: {"name": "wifi1", "dfs": false},
	} {
		resp, err := r.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: "unifi_device", Config: dynamicValue(t, r.typ, r.config(t, deviceRadios(radio))),
		})
		if err != nil {
			t.Fatal(err)
		}
		requireNoProtoErrors(t, "ValidateResourceConfig", resp.Diagnostics)
		if got := protoWarningText(resp.Diagnostics); strings.Count(got, "dfs Has No Effect") != want {
			t.Errorf("%v warns %q", radio, got)
		}
	}
}
