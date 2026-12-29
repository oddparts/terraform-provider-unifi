package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestIpsAfterReceiveNullsWhatThePlanDidNotName pins ipsAfterReceive against
// the deleted ipsSettingToModel's own behaviour, read off setting_resource.go
// before the migration (git history): every one of ips's eleven attributes --
// the nine ipsKitSpec maps plus the two suppression_alerts/suppression_whitelist
// ipsSuppressionKitSpec's own document hydrates into this same shared model --
// was conditioned on `!plan.<Attr>.IsNull() && !plan.<Attr>.IsUnknown()`,
// mirroring the controller's value only when the practitioner's own
// plan/prior named the attribute, else forcing null. This alternates
// configured/unconfigured across every kind (bool, string and list) so both
// branches are covered.
func TestIpsAfterReceiveNullsWhatThePlanDidNotName(t *testing.T) {
	ctx := context.Background()
	sdk := &settings.Ips{}

	honeypotType := types.ObjectType{AttrTypes: ipsHoneypotAttrTypes}
	whitelistType := types.ObjectType{AttrTypes: ipsSuppressionWhitelistAttrTypes}
	alertType := types.ObjectType{AttrTypes: ipsSuppressionAlertsAttrTypes}
	trackingType := types.ObjectType{AttrTypes: ipsSuppressionAlertsTrackingAttrTypes}

	honeypot, diags := types.ListValueFrom(ctx, honeypotType, []ipsHoneypotModel{{
		IPAddress: types.StringValue("10.1.10.254"),
		NetworkID: types.StringValue("net-a"),
		Version:   types.StringValue("v4"),
	}})
	if diags.HasError() {
		t.Fatalf("building honeypot: %v", diags)
	}
	whitelist, diags := types.ListValueFrom(ctx, whitelistType, []ipsSuppressionWhitelistModel{{
		Direction: types.StringValue("both"),
		Mode:      types.StringValue("ip"),
		Value:     types.StringValue("10.0.0.5"),
	}})
	if diags.HasError() {
		t.Fatalf("building whitelist: %v", diags)
	}
	tracking, diags := types.ListValueFrom(ctx, trackingType, []ipsSuppressionAlertsTrackingModel{})
	if diags.HasError() {
		t.Fatalf("building tracking: %v", diags)
	}
	alerts, diags := types.ListValueFrom(ctx, alertType, []ipsSuppressionAlertsModel{{
		Category:  types.StringValue("malware"),
		Gid:       types.Int64Value(1),
		ID:        types.Int64Value(2001),
		Signature: types.StringValue("ET MALWARE"),
		Type:      types.StringValue("track"),
		Tracking:  tracking,
	}})
	if diags.HasError() {
		t.Fatalf("building alerts: %v", diags)
	}
	categories, diags := types.ListValueFrom(ctx, types.StringType, []string{"tor"})
	if diags.HasError() {
		t.Fatalf("building enabled_categories: %v", diags)
	}
	networks, diags := types.ListValueFrom(ctx, types.StringType, []string{"net-1"})
	if diags.HasError() {
		t.Fatalf("building enabled_networks: %v", diags)
	}

	// model starts as whatever Spec.ToModel (ipsKitSpec's own Fields) and
	// ipsSuppressionKitSpec's own document Read would have decoded straight
	// off the wire, before ipsAfterReceive applies the plan-conditioned
	// nulls -- every field carries a concrete, non-null value.
	model := &settingIpsModel{
		AdvancedFilteringPreference:         types.StringValue("manual"),
		ContentFilteringBlockingPageEnabled: types.BoolValue(true),
		EnabledCategories:                   categories,
		EnabledNetworks:                     networks,
		Honeypot:                            honeypot,
		HoneypotEnabled:                     types.BoolValue(true),
		IPsMode:                             types.StringValue("ips"),
		MemoryOptimized:                     types.BoolValue(true),
		RestrictTorrents:                    types.BoolValue(true),
		SuppressionWhitelist:                whitelist,
		SuppressionAlerts:                   alerts,
	}

	// prior alternates configured/unconfigured, in settingIpsModel's own
	// declaration order, exercising both branches of ipsAfterReceive for
	// every kind: AdvancedFilteringPreference configured,
	// ContentFilteringBlockingPageEnabled not, EnabledCategories configured,
	// and so on through SuppressionAlerts.
	prior := settingIpsModel{
		AdvancedFilteringPreference: types.StringValue("manual"),
		// ContentFilteringBlockingPageEnabled left null: unconfigured.
		EnabledCategories: categories,
		// EnabledNetworks left null: unconfigured.
		Honeypot: honeypot,
		// HoneypotEnabled left null: unconfigured.
		// IPSMode left null: unconfigured.
		MemoryOptimized: types.BoolValue(true),
		// RestrictTorrents left null: unconfigured.
		// SuppressionWhitelist left null: unconfigured.
		SuppressionAlerts: alerts,
	}

	if diags := ipsAfterReceive(ctx, sdk, model, prior); diags.HasError() {
		t.Fatalf("ipsAfterReceive: %v", diags)
	}

	if model.AdvancedFilteringPreference.IsNull() {
		t.Error("advanced_filtering_preference = null, want the decoded value kept (configured in prior)")
	}
	if !model.ContentFilteringBlockingPageEnabled.IsNull() {
		t.Errorf("content_filtering_blocking_page_enabled = %v, want null (unconfigured in prior)",
			model.ContentFilteringBlockingPageEnabled)
	}
	if model.EnabledCategories.IsNull() {
		t.Error("enabled_categories = null, want the decoded value kept (configured in prior)")
	}
	if !model.EnabledNetworks.IsNull() {
		t.Errorf("enabled_networks = %v, want null (unconfigured in prior)", model.EnabledNetworks)
	}
	if model.Honeypot.IsNull() {
		t.Error("honeypot = null, want the decoded value kept (configured in prior)")
	}
	if !model.HoneypotEnabled.IsNull() {
		t.Errorf("honeypot_enabled = %v, want null (unconfigured in prior)", model.HoneypotEnabled)
	}
	if !model.IPsMode.IsNull() {
		t.Errorf("ips_mode = %v, want null (unconfigured in prior)", model.IPsMode)
	}
	if model.MemoryOptimized.IsNull() {
		t.Error("memory_optimized = null, want the decoded value kept (configured in prior)")
	}
	if !model.RestrictTorrents.IsNull() {
		t.Errorf("restrict_torrents = %v, want null (unconfigured in prior)", model.RestrictTorrents)
	}
	if !model.SuppressionWhitelist.IsNull() {
		t.Errorf("suppression_whitelist = %v, want null (unconfigured in prior)", model.SuppressionWhitelist)
	}
	if model.SuppressionAlerts.IsNull() {
		t.Error("suppression_alerts = null, want the decoded value kept (configured in prior)")
	}
}

// TestIpsSuppressionAttributesMapToNamedSDKMembers resolves the ambiguity
// schema_model_agreement_test.go's declaredAmbiguous map records for
// "unifi_setting.ips.suppression_alerts.tracking" and
// "unifi_setting.ips.suppression_whitelist": both ipsSuppressionAlertsTrackingModel
// and ipsSuppressionWhitelistModel share the same member shape
// (direction/mode/value), so which one a given schema path resolves to
// cannot be told apart by shape alone. This pins the actual wire each
// terraform attribute reaches: suppression_whitelist must land on
// settings.IpsSuppression's own "whitelist" member, and an alert's own
// tracking sub-list must stay scoped to that one alert's own
// SettingIpsSuppressionAlerts.Tracking -- never confused with the top-level
// whitelist, despite the identical shape -- in both directions (ToSDK/write
// and ToModel/read).
func TestIpsSuppressionAttributesMapToNamedSDKMembers(t *testing.T) {
	ctx := context.Background()
	spec := ipsSuppressionKitSpec()

	whitelistType := types.ObjectType{AttrTypes: ipsSuppressionWhitelistAttrTypes}
	trackingType := types.ObjectType{AttrTypes: ipsSuppressionAlertsTrackingAttrTypes}
	alertType := types.ObjectType{AttrTypes: ipsSuppressionAlertsAttrTypes}

	whitelist, diags := types.ListValueFrom(ctx, whitelistType, []ipsSuppressionWhitelistModel{{
		Direction: types.StringValue("src"),
		Mode:      types.StringValue("subnet"),
		Value:     types.StringValue("10.0.0.0/24"),
	}})
	if diags.HasError() {
		t.Fatalf("building suppression_whitelist: %v", diags)
	}
	tracking, diags := types.ListValueFrom(ctx, trackingType, []ipsSuppressionAlertsTrackingModel{{
		Direction: types.StringValue("dest"),
		Mode:      types.StringValue("network"),
		Value:     types.StringValue("net-id-1"),
	}})
	if diags.HasError() {
		t.Fatalf("building the alert's own tracking: %v", diags)
	}
	alerts, diags := types.ListValueFrom(ctx, alertType, []ipsSuppressionAlertsModel{{
		Category:  types.StringValue("malware"),
		Gid:       types.Int64Value(1),
		ID:        types.Int64Value(2001),
		Signature: types.StringValue("ET MALWARE"),
		Type:      types.StringValue("track"),
		Tracking:  tracking,
	}})
	if diags.HasError() {
		t.Fatalf("building suppression_alerts: %v", diags)
	}

	model := &settingIpsModel{SuppressionWhitelist: whitelist, SuppressionAlerts: alerts}
	sdk, diags := spec.ToSDK(ctx, model)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}

	if len(sdk.Whitelist) != 1 || util.OrZero(sdk.Whitelist[0].Direction) != "src" ||
		util.OrZero(sdk.Whitelist[0].Mode) != "subnet" || util.OrZero(sdk.Whitelist[0].Value) != "10.0.0.0/24" {
		t.Fatalf("Whitelist = %+v, want the one configured suppression_whitelist entry, "+
			"named on the wire as \"whitelist\"", sdk.Whitelist)
	}
	if len(sdk.Alerts) != 1 {
		t.Fatalf("Alerts = %+v, want exactly the one configured suppression_alerts entry", sdk.Alerts)
	}
	alert := sdk.Alerts[0]
	if util.OrZero(alert.Category) != "malware" || alert.Gid == nil || *alert.Gid != 1 ||
		alert.ID == nil || *alert.ID != 2001 || util.OrZero(alert.Signature) != "ET MALWARE" || util.OrZero(alert.Type) != "track" {
		t.Fatalf("Alerts[0] = %+v, want the configured suppression_alerts entry", alert)
	}
	if len(alert.Tracking) != 1 || util.OrZero(alert.Tracking[0].Direction) != "dest" ||
		util.OrZero(alert.Tracking[0].Mode) != "network" || util.OrZero(alert.Tracking[0].Value) != "net-id-1" {
		t.Fatalf("Alerts[0].Tracking = %+v, want the alert's own tracking entry -- not "+
			"the top-level suppression_whitelist entry, whose members share the same shape",
			alert.Tracking)
	}

	// And the read direction: settings.IpsSuppression's "alerts"/"whitelist"
	// must decode onto suppression_alerts/suppression_whitelist
	// respectively, not swapped.
	var out settingIpsModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	var outWhitelist []ipsSuppressionWhitelistModel
	if diags := out.SuppressionWhitelist.ElementsAs(ctx, &outWhitelist, false); diags.HasError() {
		t.Fatalf("decoding suppression_whitelist: %v", diags)
	}
	if len(outWhitelist) != 1 || outWhitelist[0].Value.ValueString() != "10.0.0.0/24" {
		t.Errorf("suppression_whitelist read back as %+v, want the one whitelist entry", outWhitelist)
	}
	var outAlerts []ipsSuppressionAlertsModel
	if diags := out.SuppressionAlerts.ElementsAs(ctx, &outAlerts, false); diags.HasError() {
		t.Fatalf("decoding suppression_alerts: %v", diags)
	}
	if len(outAlerts) != 1 || outAlerts[0].Signature.ValueString() != "ET MALWARE" ||
		outAlerts[0].Gid.ValueInt64() != 1 {
		t.Errorf("suppression_alerts read back as %+v, want the one alert entry", outAlerts)
	}
}

// A plan naming one attribute patches that one alone.
func TestIpsSpecPatchesOnlyTheFieldsThePlanSet(t *testing.T) {
	body, diags := ipsKitSpec().PatchBody(t.Context(),
		&settingIpsModel{RestrictTorrents: types.BoolValue(true)}, &settingIpsModel{})
	if diags.HasError() {
		t.Fatal(diags)
	}
	if len(body) != 1 || body["restrict_torrents"] != true {
		t.Errorf("patch = %v, want restrict_torrents alone", body)
	}
}

// TestIpsSuppressionIsWrittenOnlyWhenConfigured pins the deleted
// ipsSuppressionConfigured's own predicate, now falling out of
// SpecDocument's own empty-patch skip: a plan that names neither
// suppression_alerts nor suppression_whitelist produces an empty patch, and
// specDocumentWrite returns before writing (and so before any
// HTTP call) ever runs.
func TestIpsSuppressionIsWrittenOnlyWhenConfigured(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/proxy/network/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
			return
		}
		t.Errorf("unexpected request %s %s; an unconfigured ips_suppression must not touch "+
			"the controller at all", req.Method, req.URL.Path)
	}))
	t.Cleanup(server.Close)

	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	document := ipsSuppressionKitDocument(api)
	plan := &settingIpsModel{
		// Both suppression lists left null: unconfigured. A non-suppression
		// attribute is set to prove the predicate is scoped to suppression
		// alone, not "is the section object configured at all".
		IPsMode: types.StringValue("disabled"),
	}
	prior := *plan
	diags := document.Write(context.Background(), "default", plan, &prior, "Creating")
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
}

// TestIpsSuppressionNotFoundIsTheControllerTooOldDiagnostic pins
// ipsSuppressionKitDocument's OnWriteNotFound: a controller old enough to
// lack the ips_suppression endpoint answers the write with a NotFoundError
// (UpdateSetting's own len(data)!=1 rule), which must surface as the
// deleted writeIpsSuppression's exact diagnostic, not the generic "Error
// Creating IPS Suppression Setting".
func TestIpsSuppressionNotFoundIsTheControllerTooOldDiagnostic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
		case req.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"meta":{},"data":[]}`))
		case req.Method == http.MethodPut:
			// The controller does not recognise ips_suppression: it answers
			// with no data, and the SDK's reread finds no section.
			_, _ = w.Write([]byte(`{"meta":{},"data":[]}`))
		default:
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	document := ipsSuppressionKitDocument(api)
	whitelist, diags := types.ListValueFrom(context.Background(),
		types.ObjectType{AttrTypes: ipsSuppressionWhitelistAttrTypes},
		[]ipsSuppressionWhitelistModel{{
			Direction: types.StringValue("both"),
			Mode:      types.StringValue("ip"),
			Value:     types.StringValue("10.0.0.5"),
		}})
	if diags.HasError() {
		t.Fatalf("building the configured whitelist: %v", diags)
	}
	plan := &settingIpsModel{SuppressionWhitelist: whitelist}
	prior := *plan
	diags = document.Write(context.Background(), "default", plan, &prior, "Creating")
	if !diags.HasError() {
		t.Fatal("expected the controller-too-old diagnostic")
	}
	got := diags.Errors()
	wantSummary := "IPS Suppression Not Supported By This Controller"
	if len(got) != 1 || got[0].Summary() != wantSummary {
		t.Fatalf("diagnostics = %v, want a single %q summary", diags, wantSummary)
	}
	wantDetail := "The `suppression_alerts` and `suppression_whitelist` attributes are stored in " +
		"the `ips_suppression` setting, which this controller does not expose. UniFi " +
		"Network 10.x moved them out of the `ips` setting. Remove them from the `ips` " +
		"block, or upgrade the controller."
	if got[0].Detail() != wantDetail {
		t.Errorf("detail = %q, want the legacy writeIpsSuppression text verbatim:\n%q", got[0].Detail(), wantDetail)
	}
}

// TestIpsSuppressionDocumentReadNotFoundYieldsEmptyLists pins
// ipsSuppressionKitBackend's own not-found tolerance (see
// setting_ips_descriptor.go's top comment for why this lives at the
// backend rather than through OnReadNotFound the way usg_geo's does): a
// controller that predates the split, or a site that never configured
// suppression, answers Read with a NotFoundError, which the backend
// absorbs into a zero &settings.IpsSuppression{} rather than propagating
// it -- so Spec.ToModel still runs, and ObjectListField's own KeepZero
// elision decodes the zero Alerts/Whitelist slices as empty, non-null,
// lists. This is a Document-level behaviour, independent of whether the
// plan configured either list: SpecSection's own ipsAfterReceive is what
// later nulls it back down for an attribute the plan never named.
func TestIpsSuppressionDocumentReadNotFoundYieldsEmptyLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"meta":{},"data":[]}`))
	}))
	t.Cleanup(server.Close)

	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	document := ipsSuppressionKitDocument(api)
	var model settingIpsModel
	diags := document.Read(context.Background(), "default", &model)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if model.SuppressionAlerts.IsNull() || len(model.SuppressionAlerts.Elements()) != 0 {
		t.Errorf("suppression_alerts = %v, want a non-null empty list (readIpsSection's own "+
			"not-found tolerance, reproduced at the backend)", model.SuppressionAlerts)
	}
	if model.SuppressionWhitelist.IsNull() || len(model.SuppressionWhitelist.Elements()) != 0 {
		t.Errorf("suppression_whitelist = %v, want a non-null empty list", model.SuppressionWhitelist)
	}
}

// TestIpsNestedSchemaHasExactlyItsAttributes guards ipsNestedSchema's type
// assertion against a generator regression: "ips" moving off
// SingleNestedAttribute would panic every conformance test above instead
// of naming the actual problem, so this pins the shape ahead of that.
func TestIpsNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["ips"]; !ok {
		t.Fatal(`the generated setting schema has no "ips" attribute`)
	}
	nested := ipsNestedSchema(ctx)
	if len(nested.Attributes) != 11 {
		t.Errorf("ips has %d attribute(s), want 11; update ipsKitSpec/ipsSuppressionKitSpec "+
			"and this count together", len(nested.Attributes))
	}
}

// TestIpsSuppressionNestedSchemaHasExactlyItsAttributes is
// TestIpsNestedSchemaHasExactlyItsAttributes' counterpart for
// ipsSuppressionNestedSchema: exactly the two
// suppression_alerts/suppression_whitelist attributes, filtered out of
// ips's own eleven.
func TestIpsSuppressionNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	nested := ipsSuppressionNestedSchema(ctx)
	if len(nested.Attributes) != 2 {
		t.Errorf("ips_suppression has %d attribute(s), want 2; update ipsSuppressionKitSpec "+
			"and this count together", len(nested.Attributes))
	}
	for _, name := range []string{"suppression_alerts", "suppression_whitelist"} {
		if nested.Attributes[name] == nil {
			t.Errorf("ips_suppression's nested schema is missing %q", name)
		}
	}
}
