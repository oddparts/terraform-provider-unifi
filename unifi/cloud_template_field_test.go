package unifi

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

var populatedCloudTemplate = cloudTemplateValues{
	AllowOverrides: new(true), ConfigID: new("cfg"), Detached: new(true), OrchestrationID: new("orch"),
	Order: util.Ptr[int64](2), OrganizationID: new("org"), RevisionID: new("rev"), TemplateID: new("tmpl"),
}

// cloudTemplateCase drives one surface's cloud_template through its spec:
// read from a populated SDK object, then encoded and masked from that state.
type cloudTemplateCase struct {
	read func(t *testing.T) (types.Object, []string, bool)
}

func cloudTemplateSurfaces() map[string]cloudTemplateCase {
	return map[string]cloudTemplateCase{
		"dns_record": {read: func(t *testing.T) (types.Object, []string, bool) {
			ctx := context.Background()
			spec := dnsRecordKitSpec()
			tmpl := ui.DNSRecordCloudTemplate(populatedCloudTemplate)
			var model dnsRecordKitModel
			if diags := spec.ToModel(ctx, &ui.DNSRecord{ID: "x", CloudTemplate: &tmpl}, &model, "default"); diags.HasError() {
				t.Fatalf("ToModel() errors: %v", diags)
			}
			body, diags := spec.PatchBody(ctx, &model, &model)
			if diags.HasError() {
				t.Fatalf("PatchBody() errors: %v", diags)
			}
			_, sent := body["cloud_template"]
			return model.CloudTemplate, slices.Collect(maps.Keys(body)), sent
		}},
		"firewall_zone": {read: func(t *testing.T) (types.Object, []string, bool) {
			ctx := context.Background()
			spec := firewallZoneKitSpec()
			tmpl := ui.FirewallZoneCloudTemplate(populatedCloudTemplate)
			var model firewallZoneKitModel
			if diags := spec.ToModel(ctx, &ui.FirewallZone{ID: "x", CloudTemplate: &tmpl}, &model, "default"); diags.HasError() {
				t.Fatalf("ToModel() errors: %v", diags)
			}
			sdk, diags := spec.ToSDK(ctx, &model)
			if diags.HasError() {
				t.Fatalf("ToSDK() errors: %v", diags)
			}
			mask, err := spec.WireFields(&model)
			if err != nil {
				t.Fatal(err)
			}
			return model.CloudTemplate, mask, sdk.CloudTemplate != nil
		}},
		"traffic_route": {read: func(t *testing.T) (types.Object, []string, bool) {
			ctx := context.Background()
			spec := trafficRouteKitSpec()
			tmpl := ui.TrafficRouteCloudTemplate(populatedCloudTemplate)
			var model trafficRouteKitModel
			if diags := spec.ToModel(ctx, &ui.TrafficRoute{ID: "x", NetworkID: new("n"), CloudTemplate: &tmpl}, &model, "default"); diags.HasError() {
				t.Fatalf("ToModel() errors: %v", diags)
			}
			body, diags := spec.PatchBody(ctx, &model, nil)
			if diags.HasError() {
				t.Fatalf("PatchBody() errors: %v", diags)
			}
			_, sent := body["cloud_template"]
			return model.CloudTemplate, slices.Collect(maps.Keys(body)), sent
		}},
		"content_filtering": {read: func(t *testing.T) (types.Object, []string, bool) {
			ctx := context.Background()
			spec := contentFilteringKitSpec()
			tmpl := ui.ContentFilteringCloudTemplate(populatedCloudTemplate)
			var model contentFilteringKitModel
			if diags := spec.ToModel(ctx, &ui.ContentFiltering{ID: "x", CloudTemplate: &tmpl}, &model, "default"); diags.HasError() {
				t.Fatalf("ToModel() errors: %v", diags)
			}
			sdk, diags := spec.ToSDK(ctx, &model)
			if diags.HasError() {
				t.Fatalf("ToSDK() errors: %v", diags)
			}
			mask, err := spec.WireFields(&model)
			if err != nil {
				t.Fatal(err)
			}
			return model.CloudTemplate, mask, sdk.CloudTemplate != nil
		}},
		"firewall_policy": {read: func(t *testing.T) (types.Object, []string, bool) {
			ctx := context.Background()
			spec := firewallPolicyKitSpec()
			tmpl := ui.FirewallPolicyCloudTemplate(populatedCloudTemplate)
			var model firewallPolicyKitModel
			if diags := spec.ToModel(ctx, &ui.FirewallPolicy{ID: "x", CloudTemplate: &tmpl}, &model, "default"); diags.HasError() {
				t.Fatalf("ToModel() errors: %v", diags)
			}
			sdk, diags := spec.ToSDK(ctx, &model)
			if diags.HasError() {
				t.Fatalf("ToSDK() errors: %v", diags)
			}
			mask, err := spec.WireFields(&model)
			if err != nil {
				t.Fatal(err)
			}
			return model.CloudTemplate, mask, sdk.CloudTemplate != nil
		}},
	}
}

// Every surface reads cloud_template whole and never writes it: the
// attribute is Computed-only, so a value in state must not reach the wire.
func TestCloudTemplateIsReadAndNeverWritten(t *testing.T) {
	for surface, test := range cloudTemplateSurfaces() {
		t.Run(surface, func(t *testing.T) {
			object, mask, encoded := test.read(t)
			if object.IsNull() {
				t.Fatal("cloud_template read as null from a populated object")
			}
			for name, value := range object.Attributes() {
				if value.IsNull() {
					t.Errorf("cloud_template.%s read as null", name)
				}
			}
			if encoded {
				t.Error("cloud_template was encoded for a write")
			}
			if slices.Contains(mask, "cloud_template") {
				t.Errorf("mask %v names cloud_template", mask)
			}
		})
	}
}
