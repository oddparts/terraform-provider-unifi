package unifi

import (
	"context"
	"strings"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"oddparts.dev/go-unifi/meta"
)

// go-unifi records no release it serves accepting EXTERNAL_SOURCE, so the
// guard refuses it on each of them, naming which, and on any release it has
// not measured at all.
func TestExternalSourceIsRefusedUnlessMeasuredAccepted(t *testing.T) {
	for _, release := range meta.ReleaseNames {
		if want, got := "UniFi Network "+release+" is not known to accept it", externalSourceRefusal(release); !strings.Contains(got, want) {
			t.Errorf("%s: refusal = %q, want it to say %q", release, got, want)
		}
	}
	// 11.0.104 was measured by an earlier go-unifi and is no longer served.
	for _, version := range []string{"11.0.104", ""} {
		if got := externalSourceRefusal(version); !strings.Contains(got, "is not known to accept it") {
			t.Errorf("%q: refusal = %q, want the unmeasured-release reason", version, got)
		}
	}
}

// A release measured accepting EXTERNAL_SOURCE lifts the refusal, and an
// unmeasured one of the same major does not.
func TestExternalSourceLiftsWhereAReleaseAcceptsIt(t *testing.T) {
	if got := externalSourceRefusalFor("99.0.1", true, true); got != "" {
		t.Errorf("refusal = %q, want none on a release measured accepting it", got)
	}
	if got := externalSourceRefusalFor("99.0.2", false, true); got == "" {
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
