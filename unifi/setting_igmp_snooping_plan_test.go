package unifi

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"oddparts.dev/go-unifi/meta"
)

// igmpSnoopingSection is an igmp_snooping value with every attribute null
// except those set.
func igmpSnoopingSection(t *testing.T, set map[string]attr.Value) types.Object {
	t.Helper()
	values := make(map[string]attr.Value, len(igmpSnoopingAttrTypes))
	for name, attrType := range igmpSnoopingAttrTypes {
		values[name] = nullOf(t, attrType)
	}
	for name, value := range set {
		if _, ok := igmpSnoopingAttrTypes[name]; !ok {
			t.Fatalf("igmp_snooping has no attribute %q", name)
		}
		values[name] = value
	}
	object, diags := types.ObjectValue(igmpSnoopingAttrTypes, values)
	if diags.HasError() {
		t.Fatalf("build igmp_snooping: %v", diags)
	}
	return object
}

func nullOf(t *testing.T, attrType attr.Type) attr.Value {
	t.Helper()
	value, err := attrType.ValueFromTerraform(context.Background(), tftypes.NewValue(attrType.TerraformType(context.Background()), nil))
	if err != nil {
		t.Fatalf("null %s: %v", attrType, err)
	}
	return value
}

func TestIgmpSnoopingRequiredOnUpdate(t *testing.T) {
	enabled := map[string]attr.Value{"enabled": types.BoolValue(true)}
	with := func(extra map[string]attr.Value) map[string]attr.Value {
		out := map[string]attr.Value{"enabled": types.BoolValue(true)}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	none := types.ObjectNull(igmpSnoopingAttrTypes)
	tests := []struct {
		name    string
		version string
		config  map[string]attr.Value
		prior   map[string]attr.Value // nil: no prior state
		refused bool
	}{
		{"11 enabled with the default mode and no querier", "11.1.61", enabled, nil, true},
		{
			"11 explicit PRIMARY_AND_FAILOVER and no querier", "11.1.61",
			with(map[string]attr.Value{"querier_mode": types.StringValue("PRIMARY_AND_FAILOVER")}), nil, true,
		},
		{
			"11 empty primary_querier", "11.1.61",
			with(map[string]attr.Value{"primary_querier": types.StringValue("")}), nil, true,
		},
		{"10.6 records no requirement", "10.6.109", enabled, nil, false},
		{
			"11 querier_mode OFF", "11.1.61",
			with(map[string]attr.Value{"querier_mode": types.StringValue("OFF")}), nil, false,
		},
		{
			"11 primary_querier set", "11.1.61",
			with(map[string]attr.Value{"primary_querier": types.StringValue("aa:bb:cc:00:00:01")}), nil, false,
		},
		{"11 disabled", "11.1.61", map[string]attr.Value{"enabled": types.BoolValue(false)}, nil, false},
		{"11 enabled not yet known", "11.1.61", map[string]attr.Value{"enabled": types.BoolUnknown()}, nil, false},
		{
			"11 primary_querier not yet known", "11.1.61",
			with(map[string]attr.Value{"primary_querier": types.StringUnknown()}), nil, false,
		},
		{
			"11 querier_mode not yet known", "11.1.61",
			with(map[string]attr.Value{"querier_mode": types.StringUnknown()}), nil, false,
		},
		{
			"11 the controller holds querier_mode OFF", "11.1.61", enabled,
			map[string]attr.Value{"querier_mode": types.StringValue("OFF")},
			false,
		},
		{
			"11 the controller holds a primary querier", "11.1.61", enabled,
			map[string]attr.Value{
				"querier_mode":    types.StringValue("PRIMARY_AND_FAILOVER"),
				"primary_querier": types.StringValue("aa:bb:cc:00:00:01"),
			},
			false,
		},
		{
			"11 configured querier_mode outranks the stored one", "11.1.61",
			with(map[string]attr.Value{"querier_mode": types.StringValue("PRIMARY_AND_FAILOVER")}),
			map[string]attr.Value{"querier_mode": types.StringValue("OFF")},
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prior := none
			if tt.prior != nil {
				prior = igmpSnoopingSection(t, tt.prior)
			}
			diags := igmpSnoopingRequiredOnUpdate(tt.version, igmpSnoopingSection(t, tt.config), prior)
			if diags.HasError() != tt.refused {
				t.Fatalf("refused = %t, want %t: %v", diags.HasError(), tt.refused, diags)
			}
			if !tt.refused {
				return
			}
			detail := diags.Errors()[0].Detail()
			for _, want := range []string{tt.version, "igmp_snooping.primary_querier", `igmp_snooping.querier_mode = "OFF"`} {
				if !strings.Contains(detail, want) {
					t.Errorf("diagnostic lacks %q:\n%s", want, detail)
				}
			}
		})
	}
}

func TestIgmpSnoopingRequiredOnUpdateIgnoresAnUnconfiguredSection(t *testing.T) {
	if diags := igmpSnoopingRequiredOnUpdate("11.1.61", types.ObjectNull(igmpSnoopingAttrTypes),
		types.ObjectNull(igmpSnoopingAttrTypes)); diags.HasError() {
		t.Fatalf("refused a plan with no igmp_snooping section: %v", diags)
	}
}

// noPrimaryQuerierController holds the factory querier settings: the mode
// PRIMARY_AND_FAILOVER and no querier named.
func noPrimaryQuerierController(version string) *igmpSnoopingController {
	controller := newIgmpSnoopingController()
	controller.version = version
	controller.doc["primary_querier"] = ""
	controller.doc["failover_querier"] = ""
	return controller
}

func planDiagnostics(
	t *testing.T, p *settingProtocol, prior, proposed, config *tfprotov6.DynamicValue,
) []*tfprotov6.Diagnostic {
	t.Helper()
	resp, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "unifi_setting",
		PriorState:       prior,
		ProposedNewState: proposed,
		Config:           config,
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	return resp.Diagnostics
}

func protoErrorText(diags []*tfprotov6.Diagnostic) string {
	var text []string
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			text = append(text, d.Summary+": "+d.Detail)
		}
	}
	return strings.Join(text, "\n")
}

// Through the provider's plan, against a controller with no primary querier:
// 11 refuses at plan time, 10.6 plans clean, and OFF plans clean on 11.
func TestIgmpSnoopingPlanRefusesWhatTheReleaseRefuses(t *testing.T) {
	tests := []struct {
		name    string
		version string
		set     map[string]tftypes.Value
		refused bool
	}{
		{"11", "11.1.61", existingConfig(), true},
		{"10.6", "10.6.109", existingConfig(), false},
		{"11 with querier_mode OFF", "11.1.61", func() map[string]tftypes.Value {
			set := existingConfig()
			set["querier_mode"] = tftypes.NewValue(tftypes.String, "OFF")
			return set
		}(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newSettingProtocol(t, noPrimaryQuerierController(tt.version).serve(t))
			state := refreshedState(t, p)
			changed := map[string]tftypes.Value{}
			for name, value := range tt.set {
				changed[name] = value
			}
			text := protoErrorText(planDiagnostics(t, p, state, p.proposed(t, state, changed), p.config(t, tt.set)))
			if (text != "") != tt.refused {
				t.Fatalf("refused = %t, want %t: %s", text != "", tt.refused, text)
			}
			if tt.refused && !strings.Contains(text, "igmp_snooping.primary_querier") {
				t.Errorf("the error does not name the fix:\n%s", text)
			}
		})
	}
}

func TestIGMPSnoopingFactoryMatchesTheSDK(t *testing.T) {
	fields, ok := meta.Lookup("unifi/settings", "IgmpSnooping")
	if !ok {
		t.Fatal("meta has no igmp_snooping")
	}
	checked := map[string]bool{}
	for _, f := range fields {
		want, ok := igmpSnoopingFactory[f.Wire]
		for _, m := range f.Measured {
			if !ok || !m.HasFactoryDefault {
				continue
			}
			checked[f.Wire] = true
			if m.FactoryDefault != want {
				t.Errorf("%s is %q on a fresh site, not %q", f.Wire, m.FactoryDefault, want)
			}
		}
	}
	if len(checked) != len(igmpSnoopingFactory) {
		t.Errorf("only %v have a measured factory default", checked)
	}
}
