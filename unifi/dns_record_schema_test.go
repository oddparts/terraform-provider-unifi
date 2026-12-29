package unifi

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_dns_record "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dns_record"
	ui "oddparts.dev/go-unifi/unifi"
)

func TestDNSRecordSchemaUsesCompilerOutput(t *testing.T) {
	ctx := context.Background()
	generated := resource_dns_record.DnsRecordResourceSchema(ctx)
	generated.Version = 1
	generated.Attributes["timeouts"] = timeouts.Attributes(
		ctx,
		timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	)

	var response resource.SchemaResponse
	newDNSRecordKitResource().Schema(ctx, resource.SchemaRequest{}, &response)
	if response.Schema.Version != generated.Version {
		t.Fatalf("schema version = %d, want %d", response.Schema.Version, generated.Version)
	}
	if len(response.Schema.Attributes) != len(generated.Attributes) {
		t.Fatalf("schema attribute count = %d, want %d", len(response.Schema.Attributes), len(generated.Attributes))
	}
	for name, expected := range generated.Attributes {
		actual, ok := response.Schema.Attributes[name]
		if !ok {
			t.Errorf("schema is missing compiler attribute %q", name)
			continue
		}
		if reflect.TypeOf(actual) != reflect.TypeOf(expected) {
			t.Errorf("schema attribute %q type = %T, want %T", name, actual, expected)
		}
	}
}

// TestDNSRecordPortFollowsTheMeasuredRange checks port's plan-time range
// against go-unifi's measured ranges, read from the SDK's Go tables rather
// than the JSON artifact the compiler derives the validator from. The span is
// what every release serving DNSRecord accepts; each bound must pass and its
// outside neighbour must fail at plan, not at apply.
func TestDNSRecordPortFollowsTheMeasuredRange(t *testing.T) {
	var span ui.IntRange
	serving := 0
	for _, release := range ui.BehaviorByRelease {
		if release.NotServed["DNSRecord"] != "" {
			continue
		}
		bounds, ok := release.FieldRanges["DNSRecord"]["port"]
		if !ok {
			t.Fatalf("release %s serves DNSRecord but publishes no range for port", release.Release)
		}
		if serving == 0 {
			span = bounds
		} else {
			span.Min, span.Max = max(span.Min, bounds.Min), min(span.Max, bounds.Max)
		}
		serving++
	}
	if serving == 0 {
		t.Fatal("no release serves DNSRecord, so there is no range to check")
	}

	ctx := context.Background()
	var response resource.SchemaResponse
	newDNSRecordKitResource().Schema(ctx, resource.SchemaRequest{}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("build the schema: %v", response.Diagnostics)
	}
	attribute, ok := response.Schema.Attributes["port"]
	if !ok {
		t.Fatal(`schema is missing attribute "port"`)
	}
	int64Attribute, ok := attribute.(schema.Int64Attribute)
	if !ok {
		t.Fatalf(`attribute "port" is a %T, want schema.Int64Attribute`, attribute)
	}
	validatePort := func(value int64) diag.Diagnostics {
		var diags diag.Diagnostics
		for _, v := range int64Attribute.Validators {
			validateResp := &validator.Int64Response{}
			v.ValidateInt64(ctx, validator.Int64Request{
				Path:        path.Root("port"),
				ConfigValue: types.Int64Value(value),
			}, validateResp)
			diags.Append(validateResp.Diagnostics...)
		}
		return diags
	}

	for _, value := range []int64{span.Min, span.Max} {
		if diags := validatePort(value); diags.HasError() {
			t.Errorf("port = %d failed config validation, but the measured range %d..%d accepts it: %v",
				value, span.Min, span.Max, diags)
		}
	}
	for _, value := range []int64{span.Min - 1, span.Max + 1} {
		if diags := validatePort(value); !diags.HasError() {
			t.Errorf("port = %d passed config validation; want a plan-time error outside the measured range %d..%d",
				value, span.Min, span.Max)
		}
	}
}

func TestDNSRecordCompilerCutoverKeepsStateUpgrade(t *testing.T) {
	upgraders := newDNSRecordKitResource().UpgradeState(context.Background())
	if _, ok := upgraders[0]; !ok {
		t.Fatal("DNS v0 state upgrader was removed during compiler cutover")
	}
}
