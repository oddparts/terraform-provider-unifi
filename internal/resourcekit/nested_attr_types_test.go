package resourcekit

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestNestedAttrTypes(t *testing.T) {
	built := schema.Schema{
		Attributes: map[string]schema.Attribute{
			"outer": schema.SingleNestedAttribute{
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{Optional: true},
					"inner": schema.ListNestedAttribute{
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"name": schema.StringAttribute{Required: true},
							},
						},
					},
				},
			},
		},
		Blocks: map[string]schema.Block{
			"ports": schema.SetNestedBlock{
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"index": schema.Int64Attribute{Required: true},
					},
				},
			},
		},
	}

	gotInner := NestedAttrTypes(built, "outer", "inner")
	wantInner := map[string]attr.Type{"name": types.StringType}
	if !reflect.DeepEqual(gotInner, wantInner) {
		t.Errorf("NestedAttrTypes(outer, inner) = %v, want %v", gotInner, wantInner)
	}

	gotPorts := NestedAttrTypes(built, "ports")
	wantPorts := map[string]attr.Type{"index": types.Int64Type}
	if !reflect.DeepEqual(gotPorts, wantPorts) {
		t.Errorf("NestedAttrTypes(ports) = %v, want %v", gotPorts, wantPorts)
	}
}

func TestRawStateUpgrader(t *testing.T) {
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name": tftypes.String,
	}}
	upgrader := RawStateUpgrader(typ, "Failed to upgrade test state", func(state map[string]any) {
		state["name"] = "upgraded"
	})

	resp := &resource.UpgradeStateResponse{}
	upgrader.StateUpgrader(context.Background(), resource.UpgradeStateRequest{
		RawState: &tfprotov6.RawState{JSON: []byte(`{"name":"old","dropped":true}`)},
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	val, err := resp.DynamicValue.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]tftypes.Value
	if err := val.As(&m); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := m["name"].As(&name); err != nil || name != "upgraded" {
		t.Fatalf("name = %q (err=%v), want %q", name, err, "upgraded")
	}

	// Invalid JSON surfaces the caller-provided summary.
	errResp := &resource.UpgradeStateResponse{}
	upgrader.StateUpgrader(context.Background(), resource.UpgradeStateRequest{
		RawState: &tfprotov6.RawState{JSON: []byte(`{`)},
	}, errResp)
	if !errResp.Diagnostics.HasError() || errResp.Diagnostics[0].Summary() != "Failed to upgrade test state" {
		t.Fatalf("diagnostics = %v, want summary %q", errResp.Diagnostics, "Failed to upgrade test state")
	}
}
