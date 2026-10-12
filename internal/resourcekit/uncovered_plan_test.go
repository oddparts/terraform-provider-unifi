package resourcekit

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type uncoveredModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
	Vlan types.Int64  `tfsdk:"vlan"`
}

type uncoveredSDK struct {
	Name string
}

func uncoveredSpec() Spec[uncoveredModel, uncoveredSDK] {
	return Spec[uncoveredModel, uncoveredSDK]{
		TypeName: "probe",
		ID:       func(m *uncoveredModel) *types.String { return &m.ID },
		Fields: []Field[uncoveredModel, uncoveredSDK]{
			StringField[uncoveredModel, uncoveredSDK]{
				Wire:  "name",
				Model: func(m *uncoveredModel) *types.String { return &m.Name },
				SDK:   func(s *uncoveredSDK) *string { return &s.Name },
				Elide: KeepZero,
			},
		},
	}
}

func TestApplyPlanToStateReachesTheAttributesNoFieldClaims(t *testing.T) {
	spec := uncoveredSpec()
	state := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Name: types.StringValue("old"),
		Vlan: types.Int64Value(76),
	}
	plan := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Name: types.StringValue("new"),
		Vlan: types.Int64Value(81),
	}
	spec.ApplyPlanToState(&plan, &state)
	if state.Name.ValueString() != "new" {
		t.Errorf("the Field-covered attribute was not applied: %v", state.Name)
	}
	if state.Vlan.ValueInt64() != 81 {
		t.Errorf("vlan = %v, want 81; the plan's change to an attribute no Field claims "+
			"never reached the effective state, so the write carried the old value", state.Vlan)
	}
}

func TestApplyPlanToStateLeavesUnsetUncoveredAttributesAlone(t *testing.T) {
	spec := uncoveredSpec()
	state := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Name: types.StringValue("old"),
		Vlan: types.Int64Value(76),
	}
	plan := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Name: types.StringValue("new"),
		Vlan: types.Int64Null(),
	}
	spec.ApplyPlanToState(&plan, &state)
	if state.Vlan.ValueInt64() != 76 {
		t.Errorf("vlan = %v, want the state's 76; a null plan value is an absence, "+
			"not an instruction", state.Vlan)
	}

	plan.Vlan = types.Int64Unknown()
	spec.ApplyPlanToState(&plan, &state)
	if state.Vlan.IsUnknown() || state.Vlan.ValueInt64() != 76 {
		t.Errorf("vlan = %v, want the state's 76; an unknown must never overwrite a "+
			"known value", state.Vlan)
	}
}

func TestApplyPlanToStateLeavesHookOwnedAttributesToTheHook(t *testing.T) {
	// Vlan has no Field, so without HookOwned copyUncoveredPlanValues would
	// copy the plan's value over it (that is TestApplyPlanToStateReachesThe...
	// above). Marking it hook-owned means the value already in state -- what an
	// AfterReceive hook reconciled -- must survive the plan copy.
	spec := uncoveredSpec()
	spec.HookOwned = []func(*uncoveredModel) any{
		func(m *uncoveredModel) any { return &m.Vlan },
	}
	state := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Name: types.StringValue("old"),
		Vlan: types.Int64Value(76), // stands in for a hook-reconciled value
	}
	plan := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Name: types.StringValue("new"),
		Vlan: types.Int64Value(81),
	}
	spec.ApplyPlanToState(&plan, &state)
	if state.Name.ValueString() != "new" {
		t.Errorf("name = %v, want new; marking one attribute hook-owned must not "+
			"stop a Field-covered attribute from being applied", state.Name)
	}
	if state.Vlan.ValueInt64() != 76 {
		t.Errorf("vlan = %v, want the reconciled 76; a hook-owned attribute must not be "+
			"overwritten by the raw plan", state.Vlan)
	}
}

// A device imported without radios has none in state; the hook must see the plan's.
func TestUpdateHandsAHookOwnedAttributeThePlannedValue(t *testing.T) {
	r := kitResource(Backend[kitSDK]{
		UpdateFields: func(_ context.Context, _ string, in *kitSDK, _ ...string) (*kitSDK, error) {
			return &kitSDK{ID: in.ID}, nil
		},
	})
	r.Spec.Fields = nil
	r.Spec.AlwaysWire = []string{"name"}
	r.Spec.HookOwned = []func(*kitModel) any{
		func(m *kitModel) any { return &m.Name },
	}
	var hookSaw types.String
	r.Spec.AfterReceive = func(_ context.Context, _ *kitSDK, model *kitModel, _ kitModel, _ any) diag.Diagnostics {
		hookSaw = model.Name
		return nil
	}
	ctx := context.Background()
	state := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"),
		Name: types.StringValue("before"),
	})
	plan := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"),
		Name: types.StringValue("after"),
	})
	identity := kitIdentity(t)
	resp := &resource.UpdateResponse{State: state, Identity: &identity}
	r.Update(ctx, resource.UpdateRequest{
		State:  state,
		Plan:   tfsdk.Plan(plan),
		Config: tfsdk.Config(plan),
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", resp.Diagnostics)
	}
	if hookSaw.ValueString() != "after" {
		t.Errorf("the hook saw name = %v, want the planned after; a hook that rebuilds "+
			"its attribute from the old state reports the old value back", hookSaw)
	}
	var name types.String
	if diags := resp.State.GetAttribute(ctx, path.Root("name"), &name); diags.HasError() {
		t.Fatalf("reading name: %v", diags)
	}
	if name.ValueString() != "after" {
		t.Errorf("name = %v, want after; the result disagrees with the plan", name)
	}
}

func TestCopyHookOwnedPlanValuesLeavesUnsetPlanValuesAlone(t *testing.T) {
	spec := uncoveredSpec()
	spec.HookOwned = []func(*uncoveredModel) any{
		func(m *uncoveredModel) any { return &m.Vlan },
	}
	state := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Vlan: types.Int64Value(76),
	}
	plan := uncoveredModel{
		ID:   types.StringValue("id-1"),
		Vlan: types.Int64Null(),
	}
	spec.copyHookOwnedPlanValues(&plan, &state)
	if state.Vlan.ValueInt64() != 76 {
		t.Errorf("vlan = %v, want the state's 76; a null plan value is an absence, "+
			"not an instruction", state.Vlan)
	}

	plan.Vlan = types.Int64Unknown()
	spec.copyHookOwnedPlanValues(&plan, &state)
	if state.Vlan.IsUnknown() || state.Vlan.ValueInt64() != 76 {
		t.Errorf("vlan = %v, want the state's 76; an unknown must never overwrite a "+
			"known value", state.Vlan)
	}
}

func TestCreateKeepsAPlanValueTheResponseOmits(t *testing.T) {
	r := kitResource(Backend[kitSDK]{
		Create: func(_ context.Context, _ string, in *kitSDK) (*kitSDK, error) {
			return &kitSDK{ID: "made-1"}, nil // echoes nothing but the id
		},
	})
	ctx := context.Background()
	plan := kitStateWith(t, kitModel{
		Site: types.StringValue("default"), Name: types.StringValue("keep-me"),
	})
	identity := kitIdentity(t)
	resp := &resource.CreateResponse{State: kitStateWith(t, kitModel{}), Identity: &identity}
	r.Create(ctx, resource.CreateRequest{
		Plan:   tfsdk.Plan(plan),
		Config: tfsdk.Config(plan),
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create: %v", resp.Diagnostics)
	}
	var name types.String
	if diags := resp.State.GetAttribute(ctx, path.Root("name"), &name); diags.HasError() {
		t.Fatalf("reading name: %v", diags)
	}
	if name.ValueString() != "keep-me" {
		t.Errorf("name = %v, want keep-me; the response's silence unset a planned value", name)
	}
}

func TestUpdateKeepsAPlanValueTheResponseOmits(t *testing.T) {
	r := kitResource(Backend[kitSDK]{
		UpdateFields: func(_ context.Context, _ string, in *kitSDK, _ ...string) (*kitSDK, error) {
			return &kitSDK{ID: in.ID}, nil // echoes nothing but the id
		},
	})
	ctx := context.Background()
	state := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"),
		Name: types.StringValue("before"),
	})
	plan := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"),
		Name: types.StringValue("after"),
	})
	identity := kitIdentity(t)
	resp := &resource.UpdateResponse{State: state, Identity: &identity}
	r.Update(ctx, resource.UpdateRequest{
		State:  state,
		Plan:   tfsdk.Plan(plan),
		Config: tfsdk.Config(plan),
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", resp.Diagnostics)
	}
	var name types.String
	if diags := resp.State.GetAttribute(ctx, path.Root("name"), &name); diags.HasError() {
		t.Fatalf("reading name: %v", diags)
	}
	if name.ValueString() != "after" {
		t.Errorf("name = %v, want after; the response's silence unset a planned value", name)
	}
}
