package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func Test_radiusUserResource_MoveState(t *testing.T) {
	tests := []struct {
		name      string
		r         *radiusUserKitResource
		wantCount int
	}{
		{
			name:      "returns_one_mover",
			r:         newRadiusUserKitResource(),
			wantCount: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.r.MoveState(context.Background())
			if len(got) != tt.wantCount {
				t.Errorf("MoveState() returned %d movers, want %d", len(got), tt.wantCount)
			}
			// The sole mover must have a SourceSchema set.
			if got[0].SourceSchema == nil {
				t.Error("expected SourceSchema to be non-nil")
			}
		})
	}
}

func Test_radiusUserResource_moveFromAccount(t *testing.T) {
	tests := []struct {
		name          string
		req           fwresource.MoveStateRequest
		wantSkipped   bool // true means resp.TargetState should NOT be set (mover skipped)
		wantDiagError bool
	}{
		{
			name: "wrong_source_type_skipped",
			req: fwresource.MoveStateRequest{
				SourceTypeName:        "unifi_other",
				SourceProviderAddress: "registry.terraform.io/ubiquiti-community/unifi",
				SourceSchemaVersion:   0,
			},
			wantSkipped: true,
		},
		{
			name: "wrong_provider_skipped",
			req: fwresource.MoveStateRequest{
				SourceTypeName:        "unifi_account",
				SourceProviderAddress: "registry.terraform.io/someone-else/other",
				SourceSchemaVersion:   0,
			},
			wantSkipped: true,
		},
		{
			name: "correct_provider_address_with_slashes",
			req: fwresource.MoveStateRequest{
				SourceTypeName:        "unifi_account",
				SourceProviderAddress: "registry.terraform.io/ubiquiti-community/unifi",
				SourceSchemaVersion:   0,
				// SourceState is nil, so the mover returns early after passing the guard.
			},
			wantSkipped: true, // nil SourceState causes early return after provider guard
		},
		{
			name: "empty_provider_address_passes_guard",
			req: fwresource.MoveStateRequest{
				SourceTypeName:        "unifi_account",
				SourceProviderAddress: "",
				SourceSchemaVersion:   0,
				// SourceState is nil — guard passes (empty addr is allowed), then nil state guard triggers.
			},
			wantSkipped: true,
		},
		{
			name: "newer_schema_version_skipped",
			req: fwresource.MoveStateRequest{
				SourceTypeName:        "unifi_account",
				SourceProviderAddress: "registry.terraform.io/ubiquiti-community/unifi",
				SourceSchemaVersion:   3,
			},
			wantSkipped: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRadiusUserKitResource()
			resp := &fwresource.MoveStateResponse{}
			r.moveFromAccount(context.Background(), tt.req, resp)
			// We only check that no unexpected diagnostic errors were raised;
			// the guard conditions cause early returns without diagnostics.
			if tt.wantDiagError && !resp.Diagnostics.HasError() {
				t.Error("expected diagnostics error, got none")
			}
			if !tt.wantDiagError && resp.Diagnostics.HasError() {
				t.Errorf("unexpected diagnostics error: %v", resp.Diagnostics)
			}
		})
	}
}

// ubiquiti-community/unifi's account is schema version 1 and nests the tunnel.
func Test_radiusUserResource_moveNestedTunnel(t *testing.T) {
	ctx := context.Background()
	r := newRadiusUserKitResource()
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)

	resp := &fwresource.MoveStateResponse{TargetState: tfsdk.State{Schema: schemaResp.Schema}}
	r.moveFromAccount(ctx, fwresource.MoveStateRequest{
		SourceTypeName:        "unifi_account",
		SourceProviderAddress: "registry.terraform.io/ubiquiti-community/unifi",
		SourceSchemaVersion:   1,
		SourceRawState:        &tfprotov6.RawState{JSON: []byte(`{"name":"n","tunnel":{"type":13}}`)},
	}, resp)

	var tunnel types.Int64
	diags := resp.TargetState.GetAttribute(ctx, path.Root("tunnel_type"), &tunnel)
	if resp.Diagnostics.HasError() || diags.HasError() || tunnel.ValueInt64() != 13 {
		t.Fatalf("tunnel_type = %s, diagnostics %v %v", tunnel, resp.Diagnostics, diags)
	}
}
