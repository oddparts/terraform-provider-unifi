package unifi

import (
	"context"
	"slices"
	"strings"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// go-unifi records EXTERNAL_SOURCE refused or unmeasured on every release it
// serves, so the guard refuses it on each of them, naming which, and on any
// release it has not measured at all. It lifts only where a release records
// the value accepted.
func TestExternalSourceIsRefusedUnlessMeasuredAccepted(t *testing.T) {
	for _, rb := range ui.BehaviorByRelease {
		vocabulary := rb.FieldEnums["FirewallPolicy"]["source.matching_target"]
		if _, ok := vocabulary.Accepted[externalSourceTarget]; ok {
			t.Fatalf("go-unifi now records %s accepting EXTERNAL_SOURCE: revisit this test and the changelog", rb.Release)
		}
		want := "has not measured " + rb.Release + " accepting it"
		if slices.Contains(vocabulary.Refused, externalSourceTarget) {
			want = "measured " + rb.Release + " refusing it"
		}
		if got := externalSourceRefusal(rb.Release); !strings.Contains(got, want) {
			t.Errorf("%s: refusal = %q, want it to say %q", rb.Release, got, want)
		}
	}
	// 11.0.104 was measured by an earlier go-unifi and is no longer served.
	for _, version := range []string{"11.0.104", ""} {
		if got := externalSourceRefusal(version); !strings.Contains(got, "has not been measured") {
			t.Errorf("%q: refusal = %q, want the unmeasured-release reason", version, got)
		}
	}
}

// A release whose vocabulary records EXTERNAL_SOURCE accepted lifts the
// refusal. The published table never says so yet, so this swaps one in.
func TestExternalSourceLiftsWhereAReleaseAcceptsIt(t *testing.T) {
	saved := ui.BehaviorByRelease
	t.Cleanup(func() { ui.BehaviorByRelease = saved })
	ui.BehaviorByRelease = []ui.ReleaseBehavior{{
		Release: "99.0.1",
		FieldEnums: map[string]map[string]ui.EnumVocabulary{
			"FirewallPolicy": {"source.matching_target": {Accepted: map[string]string{externalSourceTarget: externalSourceTarget}}},
		},
	}}
	if got := externalSourceRefusal("99.0.1"); got != "" {
		t.Errorf("refusal = %q, want none on a release measured accepting it", got)
	}
	if got := externalSourceRefusal("99.0.2"); got == "" {
		t.Error("an unmeasured later release was allowed; a missing measurement must refuse")
	}
}

// The guard is wired into the resource's plan: a plan carrying
// EXTERNAL_SOURCE fails on the attribute, and one carrying another target
// passes.
func TestFirewallPolicyPlanRefusesExternalSource(t *testing.T) {
	ctx := context.Background()
	r := newFirewallPolicyKitResource()
	r.ControllerVersion = func() string { return "11.1.61" }
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
	typ, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatal("the firewall policy schema is not an object")
	}
	plan := func(target string) tfsdk.Plan {
		sourceType, ok := typ.AttributeTypes["source"].(tftypes.Object)
		if !ok {
			t.Fatal("source is not an object")
		}
		source := objectValue(t, sourceType, map[string]tftypes.Value{
			"matching_target": tftypes.NewValue(tftypes.String, target),
		})
		return tfsdk.Plan{Schema: schemaResp.Schema, Raw: objectValue(t, typ, map[string]tftypes.Value{"source": source})}
	}
	for target, wantError := range map[string]bool{externalSourceTarget: true, "ANY": false} {
		p := plan(target)
		resp := &fwresource.ModifyPlanResponse{Plan: p}
		r.ModifyPlan(ctx, fwresource.ModifyPlanRequest{
			Plan:   p,
			Config: tfsdk.Config(p),
			State:  tfsdk.State{Schema: p.Schema, Raw: tftypes.NewValue(typ, nil)},
		}, resp)
		if resp.Diagnostics.HasError() != wantError {
			t.Errorf("matching_target %s: errors = %v, want error %t", target, resp.Diagnostics, wantError)
		}
	}
}
