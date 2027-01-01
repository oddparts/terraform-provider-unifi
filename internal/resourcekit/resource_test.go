package resourcekit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

type kitModel struct {
	ID       types.String   `tfsdk:"id"`
	Site     types.String   `tfsdk:"site"`
	Name     types.String   `tfsdk:"name"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
	// Nested is not in kitSchema: the object field's tests drive it directly
	// rather than through framework state, and adding it to the schema would
	// change every other test's state fixture.
	Nested types.Object `tfsdk:"-"`
}

type kitSDK struct {
	ID   string
	Name *string
	// Nested carries a real SDK nested type, so the object field's tests run
	// against the same struct firewall_policy sends rather than a stand-in.
	Nested *ui.FirewallPolicySource
}

type kitPatch struct {
	Name ui.Opt[string] `json:"name,omitzero"`
}

// kitWrites answers a create and an update with what write makes of the members
// sent. An update carries the id it was addressed to.
func kitWrites(write func(in *kitSDK) (*kitSDK, error)) Patcher[kitModel, kitSDK] {
	from := CreateFrom[kitModel, kitSDK, kitPatch](
		func(_ context.Context, _ string, in *kitSDK) (*kitSDK, error) { return write(in) })
	return PatchBackend[kitModel, kitSDK, kitPatch]{
		Create: from,
		Patch: func(ctx context.Context, site, id string, p *kitPatch) (*kitSDK, error) {
			out, err := from(ctx, site, Change[kitModel]{}, p)
			if out != nil {
				out.ID = id
			}
			return out, err
		},
	}
}

func kitSchema(ctx context.Context) schema.Schema {
	return schema.Schema{Attributes: map[string]schema.Attribute{
		"id":   schema.StringAttribute{Computed: true},
		"site": schema.StringAttribute{Optional: true, Computed: true},
		"name": schema.StringAttribute{Required: true},
		"timeouts": timeouts.Attributes(
			ctx,
			timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		),
	}}
}

func kitTimeoutTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"create": types.StringType, "read": types.StringType,
		"update": types.StringType, "delete": types.StringType,
	}
}

// kitResource builds a Resource whose Backend is entirely under the test's
// control, so what the kit sends and what it does with the answer are both
// observable.
func kitResource(backend Backend[kitSDK]) *Resource[kitModel, kitSDK] {
	r := &Resource[kitModel, kitSDK]{}
	r.Spec = Spec[kitModel, kitSDK]{
		TypeName: "kit_probe",
		Subject:  "Kit Probe",
		New:      func() *kitSDK { return &kitSDK{} },
		ID:       func(m *kitModel) *types.String { return &m.ID },
		Site:     func(m *kitModel) *types.String { return &m.Site },
		Timeouts: func(m *kitModel) *timeouts.Value { return &m.Timeouts },
		Fields: []Field[kitModel, kitSDK]{
			Patched(StringField[kitModel, kitSDK]{
				Wire:  "name",
				Model: func(m *kitModel) *types.String { return &m.Name },
				SDK:   func(s *kitSDK) **string { return &s.Name },
				Elide: KeepZero,
			}, func(p *kitPatch) *ui.Opt[string] { return &p.Name }),
		},
		Backend: backend,
	}
	r.Spec.Backend.GetID = func(s *kitSDK) string { return s.ID }
	r.DefaultSite = "default"
	return r
}

// kitIdentity builds the resource identity the kit writes to on Create and
// Update. Not test scaffolding: Create and Update call
// resp.Identity.SetAttribute unconditionally, so a test resource needs one to
// avoid a runtime panic.
func kitIdentity(t *testing.T) tfsdk.ResourceIdentity {
	t.Helper()
	ctx := context.Background()
	r := &Resource[kitModel, kitSDK]{}
	resp := &resource.IdentitySchemaResponse{}
	r.IdentitySchema(ctx, resource.IdentitySchemaRequest{}, resp)
	identity := tfsdk.ResourceIdentity{Schema: resp.IdentitySchema}
	identity.Raw = tftypes.NewValue(resp.IdentitySchema.Type().TerraformType(ctx), nil)
	return identity
}

func kitStateWith(t *testing.T, model kitModel) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: kitSchema(ctx)}
	model.Timeouts = timeouts.Value{Object: types.ObjectNull(kitTimeoutTypes())}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("build state: %v", diags)
	}
	return state
}

func TestDeleteTreatsAnAbsentObjectAsSuccess(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		deleteErr error
		wantError bool
	}{
		{"already gone", &ui.NotFoundError{}, false},
		{"deleted cleanly", nil, false},
		{"transport failure", errors.New("connection reset"), true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			called := false
			r := kitResource(Backend[kitSDK]{
				Delete: func(context.Context, string, string) error {
					called = true
					return testCase.deleteErr
				},
			})
			state := kitStateWith(t, kitModel{
				ID: types.StringValue("id-1"), Site: types.StringValue("default"),
				Name: types.StringValue("probe"),
			})
			resp := &resource.DeleteResponse{State: state}
			r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)

			if !called {
				t.Fatal("the backend Delete was never reached, so this case asserts nothing")
			}
			if got := resp.Diagnostics.HasError(); got != testCase.wantError {
				t.Errorf("HasError() = %v, want %v: %v", got, testCase.wantError, resp.Diagnostics)
			}
		})
	}
}

func TestReadRemovesAnObjectTheControllerNoLongerHas(t *testing.T) {
	r := kitResource(Backend[kitSDK]{
		Read: func(context.Context, string, string) (*kitSDK, error) {
			return nil, &ui.NotFoundError{}
		},
	})
	state := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"),
		Name: types.StringValue("probe"),
	})
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Read errored on an absent object: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("state survived a not-found Read; the resource should have been removed " +
			"so a later apply recreates it")
	}
}

func TestReadKeepsStateWhenTheControllerIsUnreachable(t *testing.T) {
	r := kitResource(Backend[kitSDK]{
		Read: func(context.Context, string, string) (*kitSDK, error) {
			return nil, errors.New("connection reset")
		},
	})
	state := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"),
		Name: types.StringValue("probe"),
	})
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("a transport failure was reported as success")
	}
	if resp.State.Raw.IsNull() {
		t.Error("state was removed on a transport failure; a network blip would " +
			"destroy and recreate a live object")
	}
}

func TestCreateSendsTheModelAndKeepsTheReturnedID(t *testing.T) {
	var sent *kitSDK
	r := kitResource(Backend[kitSDK]{})
	r.Spec.Patch = kitWrites(func(in *kitSDK) (*kitSDK, error) {
		sent = in
		return &kitSDK{ID: "assigned-by-controller", Name: in.Name}, nil
	})
	plan := kitStateWith(t, kitModel{
		ID: types.StringUnknown(), Site: types.StringValue("default"),
		Name: types.StringValue("probe"),
	})
	resp := &resource.CreateResponse{
		State:    tfsdk.State{Schema: kitSchema(context.Background())},
		Identity: func() *tfsdk.ResourceIdentity { id := kitIdentity(t); return &id }(),
	}
	r.Create(context.Background(),
		resource.CreateRequest{Plan: tfsdk.Plan(plan), Config: tfsdk.Config(plan)}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Create: %v", resp.Diagnostics)
	}
	if sent == nil {
		t.Fatal("the create was never sent")
	}
	if util.OrZero(sent.Name) != "probe" {
		t.Errorf("the name did not reach the controller: %q", util.OrZero(sent.Name))
	}
	var stored kitModel
	if diags := resp.State.Get(context.Background(), &stored); diags.HasError() {
		t.Fatalf("read back state: %v", diags)
	}
	if stored.ID.ValueString() != "assigned-by-controller" {
		t.Errorf("the controller-assigned id was not stored: %q", stored.ID.ValueString())
	}
}

// A field reads an answer against the plan after a write and against the state
// on a refresh, and every operation hands it the prefetch.
func TestFieldsSeeWhatIsKnownAndThePrefetch(t *testing.T) {
	ctx := context.Background()
	var seen *Received[kitModel]
	newResource := func() *Resource[kitModel, kitSDK] {
		seen = nil
		r := kitResource(Backend[kitSDK]{
			Read: func(context.Context, string, string) (*kitSDK, error) {
				return &kitSDK{ID: "id-1", Name: new("reported")}, nil
			},
		})
		r.Spec.Patch = kitWrites(func(in *kitSDK) (*kitSDK, error) {
			return &kitSDK{ID: "id-1", Name: in.Name}, nil
		})
		r.Spec.Prefetch = func(context.Context, string) (any, diag.Diagnostics) { return "inventory", nil }
		r.Spec.Fields = append(r.Spec.Fields, CustomField[kitModel, kitSDK, kitPatch]{
			Read: func(_ context.Context, _ *kitSDK, in Received[kitModel], _ *kitModel) diag.Diagnostics {
				seen = &in
				return nil
			},
		})
		return r
	}
	stored := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"), Name: types.StringValue("stored"),
	})
	planned := kitStateWith(t, kitModel{
		ID: types.StringUnknown(), Site: types.StringValue("default"), Name: types.StringValue("planned"),
	})
	for _, test := range []struct {
		operation, name string
		written         bool
		run             func() diag.Diagnostics
	}{
		{"create", "planned", true, func() diag.Diagnostics {
			identity := kitIdentity(t)
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: kitSchema(ctx)}, Identity: &identity}
			newResource().Create(ctx, resource.CreateRequest{
				Plan: tfsdk.Plan(planned), Config: tfsdk.Config(planned),
			}, resp)
			return resp.Diagnostics
		}},
		{"update", "planned", true, func() diag.Diagnostics {
			identity := kitIdentity(t)
			resp := &resource.UpdateResponse{State: stored, Identity: &identity}
			newResource().Update(ctx, resource.UpdateRequest{
				State: stored, Plan: tfsdk.Plan(planned), Config: tfsdk.Config(planned),
			}, resp)
			return resp.Diagnostics
		}},
		{"read", "stored", false, func() diag.Diagnostics {
			identity := kitIdentity(t)
			resp := &resource.ReadResponse{State: stored, Identity: &identity}
			newResource().Read(ctx, resource.ReadRequest{State: stored}, resp)
			return resp.Diagnostics
		}},
	} {
		t.Run(test.operation, func(t *testing.T) {
			if diags := test.run(); diags.HasError() {
				t.Fatal(diags)
			}
			if seen == nil {
				t.Fatal("the field was not asked to read the answer")
			}
			if got := seen.Known.Name.ValueString(); got != test.name || seen.Written != test.written {
				t.Errorf("known name = %q, written = %t, want %q and %t", got, seen.Written, test.name, test.written)
			}
			if seen.Prefetched != "inventory" {
				t.Errorf("prefetched = %v, want the site's inventory", seen.Prefetched)
			}
		})
	}
}

// sectionSpec stands in for a composite's per-section Spec
// (r2b-settings-composite, task 1): no ID, Site or Timeouts, since the
// composite owns id = site and there is no per-section timeouts block.
func sectionSpec() Spec[kitModel, kitSDK] {
	return Spec[kitModel, kitSDK]{
		TypeName: "kit_probe",
		Subject:  "Kit Probe",
		New:      func() *kitSDK { return &kitSDK{} },
		Fields: []Field[kitModel, kitSDK]{
			StringField[kitModel, kitSDK]{
				Wire:  "name",
				Model: func(m *kitModel) *types.String { return &m.Name },
				SDK:   func(s *kitSDK) **string { return &s.Name },
				Elide: KeepZero,
			},
		},
	}
}

func TestToModelLeavesIDAndSiteAloneWhenTheSpecOwnsNeither(t *testing.T) {
	spec := sectionSpec()
	sdk := &kitSDK{ID: "controller-id", Name: new("from-controller")}
	model := &kitModel{
		ID:   types.StringValue("untouched-id"),
		Site: types.StringValue("untouched-site"),
		Name: types.StringValue("stale"),
	}
	diags := spec.ToModel(context.Background(), sdk, model, "some-site")
	if diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if model.Name.ValueString() != "from-controller" {
		t.Errorf("name = %v, want from-controller; the Field-decoded attribute must still land",
			model.Name)
	}
	if model.ID.ValueString() != "untouched-id" {
		t.Errorf("id = %v, want untouched-id; a Spec with no ID accessor has nowhere to write "+
			"one and must not touch it", model.ID)
	}
	if model.Site.ValueString() != "untouched-site" {
		t.Errorf("site = %v, want untouched-site; a Spec with no Site accessor has nowhere to "+
			"write one and must not touch it", model.Site)
	}
}

// TestToModelWritesIDAndSiteWhenTheSpecOwnsBoth is the positive control: a
// whole-resource Spec must keep writing id and site exactly as before.
func TestToModelWritesIDAndSiteWhenTheSpecOwnsBoth(t *testing.T) {
	spec := sectionSpec()
	spec.ID = func(m *kitModel) *types.String { return &m.ID }
	spec.Site = func(m *kitModel) *types.String { return &m.Site }
	spec.Backend.GetID = func(s *kitSDK) string { return s.ID }

	sdk := &kitSDK{ID: "controller-id", Name: new("from-controller")}
	model := &kitModel{}
	diags := spec.ToModel(context.Background(), sdk, model, "some-site")
	if diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if model.ID.ValueString() != "controller-id" {
		t.Errorf("id = %v, want controller-id", model.ID)
	}
	if model.Site.ValueString() != "some-site" {
		t.Errorf("site = %v, want some-site", model.Site)
	}
}

// TestResourceRefusesASpecMissingIDSiteOrTimeouts is Resource's side of the
// same change: a section Spec may omit these, but Resource (the
// whole-resource server) dereferences all three directly, so a nil one is a
// descriptor defect that must fail with a clear message rather than panic.
func TestResourceRefusesASpecMissingIDSiteOrTimeouts(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		nilOut func(*Resource[kitModel, kitSDK])
	}{
		{"ID", func(r *Resource[kitModel, kitSDK]) { r.Spec.ID = nil }},
		{"Site", func(r *Resource[kitModel, kitSDK]) { r.Spec.Site = nil }},
		{"Timeouts", func(r *Resource[kitModel, kitSDK]) { r.Spec.Timeouts = nil }},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			r := kitResource(Backend[kitSDK]{})
			testCase.nilOut(r)
			plan := kitStateWith(t, kitModel{
				ID: types.StringNull(), Site: types.StringValue("default"),
				Name: types.StringValue("probe"),
			})
			resp := &resource.CreateResponse{
				State:    tfsdk.State{Schema: kitSchema(context.Background())},
				Identity: func() *tfsdk.ResourceIdentity { id := kitIdentity(t); return &id }(),
			}
			r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan(plan)}, resp)

			if !resp.Diagnostics.HasError() {
				t.Fatalf("a Resource with a nil Spec.%s was accepted", testCase.name)
			}
			if !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "kit_probe") {
				t.Errorf("the error does not name the descriptor: %q",
					resp.Diagnostics.Errors()[0].Detail())
			}
			if !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), testCase.name) {
				t.Errorf("the error does not name the missing accessor %q: %q",
					testCase.name, resp.Diagnostics.Errors()[0].Detail())
			}
		})
	}
}

// TestReadUpdateDeleteRefuseASpecMissingTimeouts proves the same guard
// applies to every operation, not only Create: Timeouts is the first of the
// three accessors each of them dereferences.
func TestReadUpdateDeleteRefuseASpecMissingTimeouts(t *testing.T) {
	state := kitStateWith(t, kitModel{
		ID: types.StringValue("id-1"), Site: types.StringValue("default"),
		Name: types.StringValue("probe"),
	})

	t.Run("Read", func(t *testing.T) {
		r := kitResource(Backend[kitSDK]{
			Read: func(context.Context, string, string) (*kitSDK, error) {
				return &kitSDK{ID: "id-1", Name: new("probe")}, nil
			},
		})
		r.Spec.Timeouts = nil
		resp := &resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("a Resource with a nil Spec.Timeouts was accepted by Read")
		}
	})

	t.Run("Update", func(t *testing.T) {
		r := kitResource(Backend[kitSDK]{})
		r.Spec.Timeouts = nil
		identity := kitIdentity(t)
		resp := &resource.UpdateResponse{State: state, Identity: &identity}
		r.Update(context.Background(), resource.UpdateRequest{State: state, Plan: tfsdk.Plan(state)}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("a Resource with a nil Spec.Timeouts was accepted by Update")
		}
	})

	t.Run("Delete", func(t *testing.T) {
		r := kitResource(Backend[kitSDK]{
			Delete: func(context.Context, string, string) error { return nil },
		})
		r.Spec.Timeouts = nil
		resp := &resource.DeleteResponse{State: state}
		r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("a Resource with a nil Spec.Timeouts was accepted by Delete")
		}
	})
}

func TestResourceCachesScopedLookup(t *testing.T) {
	calls := 0
	r := kitResource(Backend[kitSDK]{})
	r.SchemaSpec.Resource = func(ctx context.Context) schema.Schema {
		calls++
		return kitSchema(ctx)
	}
	ctx := context.Background()
	for range 3 {
		var idResp resource.IdentitySchemaResponse
		r.IdentitySchema(ctx, resource.IdentitySchemaRequest{}, &idResp)
		if _, ok := idResp.IdentitySchema.Attributes["site"]; !ok {
			t.Fatal("IdentitySchema missing site")
		}
	}
	if calls != 1 {
		t.Fatalf("SchemaSpec.Resource called %d times, want 1", calls)
	}
}
