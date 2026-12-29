package resourcekit

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Network 11 answers a create on a retired v1 collection (dpiapp, dpigroup,
// firewallrule) with rc "ok" and the body echoed back without an _id, and
// stores nothing. Recording that as a resource with an empty id makes every
// later refresh fail to find it.
func TestCreateRefusesAReplyWithNoID(t *testing.T) {
	r := kitResource(Backend[kitSDK]{})
	r.Spec.Patch = kitWrites(func(in *kitSDK) (*kitSDK, error) { return &kitSDK{Name: in.Name}, nil })
	plan := kitStateWith(t, kitModel{
		ID: types.StringNull(), Site: types.StringValue("default"),
		Name: types.StringValue("probe"),
	})
	resp := &resource.CreateResponse{
		State:    tfsdk.State{Schema: kitSchema(context.Background())},
		Identity: func() *tfsdk.ResourceIdentity { id := kitIdentity(t); return &id }(),
	}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan(plan), Config: tfsdk.Config(plan)}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("a create reply with no id was accepted")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "no id") {
		t.Errorf("detail does not say what went wrong: %s", detail)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("state was written for an object the controller never stored")
	}
}
