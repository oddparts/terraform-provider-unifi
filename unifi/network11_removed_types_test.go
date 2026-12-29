package unifi

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// removedOnNetwork11 is every registered surface the SDK says Network 11 no
// longer serves, with what its refusal must name. Pinned so that a go-unifi
// bump that stops serving another collection, or serves one of these again,
// fails here and someone decides what the diagnostic should say.
var removedOnNetwork11 = map[string]string{
	"unifi_dpi_app":       "no replacement",
	"unifi_dpi_group":     "no replacement",
	"unifi_firewall_rule": "unifi_firewall_policy",
	"unifi_wlan_group":    "unifi_ap_group",
}

type removable interface {
	resource.ResourceWithModifyPlan
	RemovedOn(version string) string
}

// atVersion points a kit surface at a controller version without a login.
// ControllerVersion is promoted from the embedded kit Resource.
func atVersion(t *testing.T, res resource.Resource, version string) {
	t.Helper()
	field := reflect.ValueOf(res).Elem().FieldByName("ControllerVersion")
	if !field.IsValid() {
		t.Fatalf("%T has no ControllerVersion", res)
	}
	field.Set(reflect.ValueOf(func() string { return version }))
}

func typeName(res resource.Resource) string {
	var resp resource.MetadataResponse
	res.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "unifi"}, &resp)
	return resp.TypeName
}

// nullAttributes is a known object whose every attribute is null: enough for
// a hook that must decide before it reads anything.
func nullAttributes(t *testing.T, res resource.Resource) (tftypes.Value, tftypes.Value) {
	t.Helper()
	ctx := context.Background()
	var resp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &resp)
	typ, ok := resp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatalf("%T: schema is not an object", res)
	}
	values := map[string]tftypes.Value{}
	for name, attrType := range typ.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	return tftypes.NewValue(typ, values), tftypes.NewValue(typ, nil)
}

func schemaOf(res resource.Resource) resource.SchemaResponse {
	var resp resource.SchemaResponse
	res.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp
}

func modifyPlan(t *testing.T, res removable, destroy bool) *resource.ModifyPlanResponse {
	t.Helper()
	known, null := nullAttributes(t, res)
	s := schemaOf(res).Schema
	plan := tfsdk.Plan{Schema: s, Raw: known}
	if destroy {
		plan.Raw = null
	}
	req := resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: s, Raw: plan.Raw},
		Plan:   plan,
		State:  tfsdk.State{Schema: s, Raw: known},
	}
	resp := &resource.ModifyPlanResponse{Plan: plan}
	res.ModifyPlan(context.Background(), req, resp)
	return resp
}

func TestNetwork11RemovedTypesAreTheOnesTheSDKStoppedServing(t *testing.T) {
	var got []string
	for _, newResource := range (&unifiProvider{}).Resources(context.Background()) {
		res, ok := newResource().(removable)
		if !ok {
			continue
		}
		if res.RemovedOn("11.0.104") != "" {
			got = append(got, typeName(res))
		}
	}
	slices.Sort(got)
	want := slices.Sorted(func(yield func(string) bool) {
		for name := range removedOnNetwork11 {
			if !yield(name) {
				return
			}
		}
	})
	if !slices.Equal(got, want) {
		t.Errorf("surfaces refused on 11.0.104 = %v, want %v (ui.NotServed: %v)", got, want, ui.NotServed)
	}
}

func TestNetwork11RefusesARemovedTypeAtPlan(t *testing.T) {
	for _, newResource := range (&unifiProvider{}).Resources(context.Background()) {
		res, ok := newResource().(removable)
		if !ok {
			continue
		}
		name := typeName(res)
		mustName, removed := removedOnNetwork11[name]
		if !removed {
			continue
		}
		t.Run(name, func(t *testing.T) {
			atVersion(t, res, "10.6.109")
			if resp := modifyPlan(t, res, false); resp.Diagnostics.HasError() {
				t.Errorf("10.6.109: want the plan through, got %v", resp.Diagnostics)
			}

			atVersion(t, res, "11.0.104")
			resp := modifyPlan(t, res, false)
			if resp.Diagnostics.ErrorsCount() != 1 {
				t.Fatalf("11.0.104: want one error, got %v", resp.Diagnostics)
			}
			refusal := resp.Diagnostics.Errors()[0]
			if refusal.Summary() != resourcekit.NotServedSummary {
				t.Errorf("summary = %q", refusal.Summary())
			}
			for _, want := range []string{"Network 11", mustName, "Remove the resource from the configuration"} {
				if !strings.Contains(refusal.Detail(), want) {
					t.Errorf("detail lacks %q:\n%s", want, refusal.Detail())
				}
			}

			// Removing the resource from configuration plans a destroy,
			// which must not be refused.
			if resp := modifyPlan(t, res, true); resp.Diagnostics.HasError() {
				t.Errorf("11.0.104 destroy plan: want it through, got %v", resp.Diagnostics)
			}
		})
	}
}

// firewallRuleOn11 is unifi_firewall_rule on Network 11 with a backend that
// fails the test if anything reaches the controller.
func firewallRuleOn11(t *testing.T) *firewallRuleKitResource {
	r := newFirewallRuleKitResource()
	r.Spec.Backend.Read = func(context.Context, string, string) (*ui.FirewallRule, error) {
		t.Error("Read reached the controller")
		return nil, nil
	}
	r.Spec.Backend.Delete = func(context.Context, string, string) error {
		t.Error("Delete reached the controller")
		return nil
	}
	r.Spec.Backend.List = func(context.Context, string) ([]ui.FirewallRule, error) {
		t.Error("List reached the controller")
		return nil, nil
	}
	r.ControllerVersion = func() string { return "11.0.104" }
	return r
}

func TestNetwork11ReleasesPre11StateWithoutARequest(t *testing.T) {
	r := firewallRuleOn11(t)
	known, _ := nullAttributes(t, r)
	s := schemaOf(r).Schema
	ctx := context.Background()

	readResp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: known}}
	r.Read(ctx, resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: known}}, readResp)
	if readResp.Diagnostics.HasError() || !readResp.State.Raw.IsNull() {
		t.Errorf("refresh: want the state dropped without error, got %v", readResp.Diagnostics)
	}
	if readResp.Diagnostics.WarningsCount() != 1 {
		t.Errorf("refresh: want one warning saying why, got %v", readResp.Diagnostics)
	}

	deleteResp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: known}}
	r.Delete(ctx, resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: known}}, deleteResp)
	if deleteResp.Diagnostics.HasError() {
		t.Errorf("destroy without refresh: want success, got %v", deleteResp.Diagnostics)
	}

	importResp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: known}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "default:0123456789abcdef01234567"}, importResp)
	if !importResp.Diagnostics.HasError() ||
		importResp.Diagnostics.Errors()[0].Summary() != resourcekit.NotServedSummary {
		t.Errorf("import: want the removal error, got %v", importResp.Diagnostics)
	}

	stream := &list.ListResultsStream{}
	r.List(ctx, list.ListRequest{}, stream)
	var listed int
	for result := range stream.Results {
		listed++
		if !result.Diagnostics.HasError() ||
			result.Diagnostics.Errors()[0].Summary() != resourcekit.NotServedSummary {
			t.Errorf("list: want the removal error, got %v", result.Diagnostics)
		}
	}
	if listed != 1 {
		t.Errorf("list: want one diagnostic result, got %d", listed)
	}
}
