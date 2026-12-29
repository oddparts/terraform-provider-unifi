package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

var populatedCloudTemplate = cloudTemplateValues{
	AllowOverrides: new(true), ConfigID: new("cfg"), Detached: new(true), OrchestrationID: new("orch"),
	Order: util.Ptr[int64](2), OrganizationID: new("org"), RevisionID: new("rev"), TemplateID: new("tmpl"),
}

// Every surface reads cloud_template whole and never writes it: the
// attribute is Computed-only, so a value in state must not reach the wire.
func TestCloudTemplateIsReadAndNeverWritten(t *testing.T) {
	dns := ui.DNSRecordCloudTemplate(populatedCloudTemplate)
	zone := ui.FirewallZoneCloudTemplate(populatedCloudTemplate)
	route := ui.TrafficRouteCloudTemplate(populatedCloudTemplate)
	filtering := ui.ContentFilteringCloudTemplate(populatedCloudTemplate)
	policy := ui.FirewallPolicyCloudTemplate(populatedCloudTemplate)

	checkCloudTemplate(t, dnsRecordKitSpec(), &ui.DNSRecord{ID: "x", CloudTemplate: &dns},
		func(m *dnsRecordKitModel) types.Object { return m.CloudTemplate })
	checkCloudTemplate(t, firewallZoneKitSpec(), &ui.FirewallZone{ID: "x", CloudTemplate: &zone},
		func(m *firewallZoneKitModel) types.Object { return m.CloudTemplate })
	checkCloudTemplate(t, trafficRouteKitSpec(), &ui.TrafficRoute{ID: "x", NetworkID: new("n"), CloudTemplate: &route},
		func(m *trafficRouteKitModel) types.Object { return m.CloudTemplate })
	checkCloudTemplate(t, contentFilteringKitSpec(), &ui.ContentFiltering{ID: "x", CloudTemplate: &filtering},
		func(m *contentFilteringKitModel) types.Object { return m.CloudTemplate })
	checkCloudTemplate(t, firewallPolicyKitSpec(), &ui.FirewallPolicy{ID: "x", CloudTemplate: &policy},
		func(m *firewallPolicyKitModel) types.Object { return m.CloudTemplate })
}

func checkCloudTemplate[M, S any](
	t *testing.T, spec resourcekit.Spec[M, S], stored *S, read func(*M) types.Object,
) {
	t.Run(spec.TypeName, func(t *testing.T) {
		var model M
		if diags := spec.ToModel(t.Context(), stored, &model, "default"); diags.HasError() {
			t.Fatalf("ToModel() errors: %v", diags)
		}
		object := read(&model)
		if object.IsNull() {
			t.Fatal("cloud_template read as null from a populated object")
		}
		for name, value := range object.Attributes() {
			if value.IsNull() {
				t.Errorf("cloud_template.%s read as null", name)
			}
		}
		body, diags := spec.PatchBody(t.Context(), &model, nil)
		if diags.HasError() {
			t.Fatalf("PatchBody() errors: %v", diags)
		}
		if _, sent := body["cloud_template"]; sent {
			t.Errorf("sent %v, which names cloud_template", body)
		}
	})
}
