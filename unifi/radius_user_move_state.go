package unifi

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// Ensure unifi_radius_user advertises move support so practitioners can migrate
// a deprecated unifi_account resource with a `moved` block.
var _ resource.ResourceWithMoveState = &radiusUserKitResource{}

// MoveState lets practitioners migrate the deprecated `unifi_account` resource to
// `unifi_radius_user` in place (via a `moved` block) instead of destroy/recreate.
//
//	moved {
//	  from = unifi_account.example
//	  to   = unifi_radius_user.example
//	}
//
// `unifi_account` is a deprecated alias with this resource's schema. Its state is
// read as it fits, since ubiquiti-community/unifi nests the tunnel attributes.
func (r *radiusUserKitResource) MoveState(ctx context.Context) []resource.StateMover {
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

	return []resource.StateMover{
		{
			SourceSchema: &schemaResp.Schema,
			StateMover:   r.moveFromAccount,
		},
	}
}

// moveFromAccount handles a move originating from this provider's unifi_account.
// It is deliberately conservative: if the source provider or type is anything
// else, or the schema version is newer than ours, it returns without state so the
// framework treats this mover as skipped (and reports "implementation not found"
// rather than a bad move).
func (r *radiusUserKitResource) moveFromAccount(
	ctx context.Context,
	req resource.MoveStateRequest,
	resp *resource.MoveStateResponse,
) {
	if req.SourceTypeName != "unifi_account" {
		return
	}
	// Match on the provider type only (the last path segment), ignoring the host
	// and namespace. The address varies by context: the published provider is
	// registry.terraform.io/oddparts/unifi, but the acceptance-test
	// framework registers it as registry.terraform.io/hashicorp/unifi. Both are
	// this provider, so keying on namespace would wrongly skip the move.
	if seg := req.SourceProviderAddress; seg != "" {
		if idx := strings.LastIndex(seg, "/"); idx >= 0 {
			seg = seg[idx+1:]
		}
		if seg != "unifi" {
			return
		}
	}
	var target resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &target)
	if req.SourceSchemaVersion > target.Schema.Version || req.SourceRawState == nil {
		return
	}

	typ := target.Schema.Type().TerraformType(ctx)
	moved, err := resourcekit.UpgradeRawState(typ, req.SourceRawState.JSON, liftGroups("tunnel"))
	if err == nil {
		resp.TargetState.Raw, err = moved.Unmarshal(typ)
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to move unifi_account state", resourcekit.DiagErrorText(err))
	}
}
