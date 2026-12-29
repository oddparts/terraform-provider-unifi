package unifi

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// These tests drive unifi_setting's igmp_snooping section through the
// provider's protocol server, the way wan_release_test.go drives unifi_wan:
// whether an omitted attribute reaches the wire depends on what the framework
// plans for it, so the claim is only testable through a real plan.

// igmpSnoopingController is one stored igmp_snooping document. A PUT merges
// its body into the document, as the controller does for set/setting.
type igmpSnoopingController struct {
	doc  map[string]any
	puts []map[string]json.RawMessage
	// version is the release the controller reports, 11.1.61 when empty.
	version string
}

func (c *igmpSnoopingController) serve(t *testing.T) string {
	t.Helper()
	reply := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"meta": map[string]any{"rc": "ok"},
			"data": []any{c.doc},
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.URL.Path == "/proxy/network/status":
			w.Header().Set("Content-Type", "application/json")
			version := c.version
			if version == "" {
				version = "11.1.61"
			}
			_, _ = w.Write([]byte(`{"meta":{"server_version":"` + version + `"}}`))
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/get/setting/igmp_snooping"):
			reply(w)
		case req.Method == http.MethodPut && strings.HasSuffix(req.URL.Path, "/set/setting/igmp_snooping"):
			raw, _ := io.ReadAll(req.Body)
			var body map[string]json.RawMessage
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("the provider sent a body that is not an object: %v", err)
			}
			c.puts = append(c.puts, body)
			for k, v := range body {
				var decoded any
				_ = json.Unmarshal(v, &decoded)
				c.doc[k] = decoded
			}
			reply(w)
		default:
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// newIgmpSnoopingController holds a document carrying every querier field,
// the state the drifting controller was in: failover_querier and the rest set
// in the UI, never by Terraform.
func newIgmpSnoopingController() *igmpSnoopingController {
	return &igmpSnoopingController{doc: map[string]any{
		"_id":                                "setting-igmp",
		"key":                                "igmp_snooping",
		"site_id":                            "site-1",
		"enabled":                            true,
		"network_ids":                        []any{"net-1"},
		"auto_unknown_traffic_handling":      true,
		"flood_known_protocols":              false,
		"forward_unknown_mcast_router_ports": true,
		"fastleave_for_network_ids":          []any{"net-1"},
		"flood_unknown_multicast_for_network_ids": []any{},
		"querier_mode":              "PRIMARY_AND_FAILOVER",
		"primary_querier":           "aa:bb:cc:00:00:01",
		"failover_querier":          "aa:bb:cc:00:00:02",
		"querier_subscription_mode": "CUSTOM",
		"querier_switches":          []any{"aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02"},
		"querier_addresses": []any{
			map[string]any{
				"mac": "aa:bb:cc:00:00:01", "network_id": "net-1",
				"querier_address": "192.168.1.2", "query_interval": 125,
			},
		},
		"subscription_mode": "ALL",
		"switches":          []any{},
	}}
}

// settingProtocol is a configured provider server plus the types every
// unifi_setting request is encoded against.
type settingProtocol struct {
	server tfprotov6.ProviderServer
	typ    tftypes.Object
	igmp   tftypes.Object
}

func newSettingProtocol(t *testing.T, controllerURL string) *settingProtocol {
	t.Helper()
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		t.Fatalf("provider server: %v", err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %v", err)
	}
	providerType, ok := schemas.Provider.ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the provider schema is not an object")
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: protoObject(t, providerType, map[string]tftypes.Value{
			"api_url": tftypes.NewValue(tftypes.String, controllerURL),
			"api_key": tftypes.NewValue(tftypes.String, "test-key"),
		}),
	})
	if err != nil {
		t.Fatalf("ConfigureProvider: %v", err)
	}
	requireNoProtoErrors(t, "ConfigureProvider", configured.Diagnostics)
	typ, ok := schemas.ResourceSchemas["unifi_setting"].ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the unifi_setting schema is not an object")
	}
	igmp, ok := typ.AttributeTypes["igmp_snooping"].(tftypes.Object)
	if !ok {
		t.Fatal("unifi_setting.igmp_snooping is not an object")
	}
	return &settingProtocol{server: server, typ: typ, igmp: igmp}
}

// igmpObject builds an igmp_snooping value with every attribute null except
// those set, failing on a name the schema does not carry.
func (p *settingProtocol) igmpObject(t *testing.T, set map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	values := make(map[string]tftypes.Value, len(p.igmp.AttributeTypes))
	for name, attrType := range p.igmp.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	for name, value := range set {
		if _, ok := p.igmp.AttributeTypes[name]; !ok {
			t.Fatalf("unifi_setting.igmp_snooping has no attribute %q", name)
		}
		values[name] = value
	}
	return tftypes.NewValue(p.igmp, values)
}

// config is a unifi_setting configuration whose only section is
// igmp_snooping with the attributes set.
func (p *settingProtocol) config(t *testing.T, set map[string]tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()
	return protoObject(t, p.typ, map[string]tftypes.Value{"igmp_snooping": p.igmpObject(t, set)})
}

func (p *settingProtocol) decode(t *testing.T, dv *tfprotov6.DynamicValue) map[string]tftypes.Value {
	t.Helper()
	value, err := dv.Unmarshal(p.typ)
	if err != nil {
		t.Fatalf("decode unifi_setting: %v", err)
	}
	var attrs map[string]tftypes.Value
	if err := value.As(&attrs); err != nil {
		t.Fatalf("unifi_setting is not an object: %v", err)
	}
	return attrs
}

// igmpAttrs decodes the igmp_snooping section of a unifi_setting value.
func (p *settingProtocol) igmpAttrs(t *testing.T, dv *tfprotov6.DynamicValue) map[string]tftypes.Value {
	t.Helper()
	var attrs map[string]tftypes.Value
	if err := p.decode(t, dv)["igmp_snooping"].As(&attrs); err != nil {
		t.Fatalf("igmp_snooping is not an object: %v", err)
	}
	return attrs
}

// proposed is what core proposes when config changes only the named
// igmp_snooping attributes of prior: every other attribute keeps prior's
// value, which is core's rule for an Optional+Computed attribute the
// configuration leaves null.
func (p *settingProtocol) proposed(
	t *testing.T, prior *tfprotov6.DynamicValue, changed map[string]tftypes.Value,
) *tfprotov6.DynamicValue {
	t.Helper()
	top := p.decode(t, prior)
	igmp := p.igmpAttrs(t, prior)
	maps.Copy(igmp, changed)
	top["igmp_snooping"] = tftypes.NewValue(p.igmp, igmp)
	dv, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, top))
	if err != nil {
		t.Fatalf("encode the proposed state: %v", err)
	}
	return &dv
}

func (p *settingProtocol) read(t *testing.T, state *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
	t.Helper()
	resp, err := p.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:     "unifi_setting",
		CurrentState: state,
	})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	requireNoProtoErrors(t, "ReadResource", resp.Diagnostics)
	return resp.NewState
}

func (p *settingProtocol) plan(
	t *testing.T, prior, proposed, config *tfprotov6.DynamicValue,
) *tfprotov6.PlanResourceChangeResponse {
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
	requireNoProtoErrors(t, "PlanResourceChange", resp.Diagnostics)
	return resp
}

func (p *settingProtocol) apply(
	t *testing.T, prior, config *tfprotov6.DynamicValue, plan *tfprotov6.PlanResourceChangeResponse,
) *tfprotov6.DynamicValue {
	t.Helper()
	resp, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:       "unifi_setting",
		PriorState:     prior,
		PlannedState:   plan.PlannedState,
		Config:         config,
		PlannedPrivate: plan.PlannedPrivate,
	})
	if err != nil {
		t.Fatalf("ApplyResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "ApplyResourceChange", resp.Diagnostics)
	return resp.NewState
}

// existingConfig is the configuration the drifting deployment carries: it
// names enabled and network_ids and nothing about the querier.
func existingConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"enabled":     tftypes.NewValue(tftypes.Bool, true),
		"network_ids": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{tftypes.NewValue(tftypes.String, "net-1")}),
	}
}

// refreshedState is the state after a refresh of a controller that holds
// querier settings the configuration never names. The prior state is what
// a provider without the querier attributes left behind: the section's two
// attributes, every other one null.
func refreshedState(t *testing.T, p *settingProtocol) *tfprotov6.DynamicValue {
	t.Helper()
	prior := protoObject(t, p.typ, map[string]tftypes.Value{
		"id":            tftypes.NewValue(tftypes.String, "default"),
		"site":          tftypes.NewValue(tftypes.String, "default"),
		"igmp_snooping": p.igmpObject(t, existingConfig()),
	})
	return p.read(t, prior)
}

func requireString(t *testing.T, attrs map[string]tftypes.Value, name, want string) {
	t.Helper()
	var got string
	if err := attrs[name].As(&got); err != nil || got != want {
		t.Errorf("igmp_snooping.%s = %v, want %q", name, attrs[name], want)
	}
}

func requireStringList(t *testing.T, attrs map[string]tftypes.Value, name string, want ...string) {
	t.Helper()
	value, ok := attrs[name]
	if !ok || value.IsNull() {
		t.Fatalf("igmp_snooping.%s is absent or null, want %v", name, want)
	}
	var elems []tftypes.Value
	if err := value.As(&elems); err != nil {
		t.Fatalf("igmp_snooping.%s is not a list: %v", name, err)
	}
	got := make([]string, 0, len(elems))
	for _, e := range elems {
		var s string
		if err := e.As(&s); err != nil {
			t.Fatalf("igmp_snooping.%s element is not a string: %v", name, err)
		}
		got = append(got, s)
	}
	if !slices.Equal(got, want) {
		t.Errorf("igmp_snooping.%s = %v, want %v", name, got, want)
	}
}

// TestIgmpSnoopingReadCapturesControllerQuerierSettings is the drift case: a
// controller whose querier was set in the UI reads into state in full, so the
// controller's document and the provider's state agree.
func TestIgmpSnoopingReadCapturesControllerQuerierSettings(t *testing.T) {
	controller := newIgmpSnoopingController()
	p := newSettingProtocol(t, controller.serve(t))

	igmp := p.igmpAttrs(t, refreshedState(t, p))
	requireString(t, igmp, "failover_querier", "aa:bb:cc:00:00:02")
	requireString(t, igmp, "primary_querier", "aa:bb:cc:00:00:01")
	requireString(t, igmp, "querier_mode", "PRIMARY_AND_FAILOVER")
	requireString(t, igmp, "querier_subscription_mode", "CUSTOM")
	requireString(t, igmp, "subscription_mode", "ALL")
	requireStringList(t, igmp, "querier_switches", "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02")
	requireStringList(t, igmp, "fastleave_for_network_ids", "net-1")
	requireStringList(t, igmp, "flood_unknown_multicast_for_network_ids")
	requireStringList(t, igmp, "switches")

	for name, want := range map[string]bool{
		"auto_unknown_traffic_handling":      true,
		"flood_known_protocols":              false,
		"forward_unknown_mcast_router_ports": true,
	} {
		var got bool
		if err := igmp[name].As(&got); err != nil || got != want {
			t.Errorf("igmp_snooping.%s = %v, want %v", name, igmp[name], want)
		}
	}

	var addresses []tftypes.Value
	if err := igmp["querier_addresses"].As(&addresses); err != nil || len(addresses) != 1 {
		t.Fatalf("igmp_snooping.querier_addresses = %v, want one entry", igmp["querier_addresses"])
	}
	var entry map[string]tftypes.Value
	if err := addresses[0].As(&entry); err != nil {
		t.Fatalf("querier_addresses[0] is not an object: %v", err)
	}
	requireString(t, entry, "mac", "aa:bb:cc:00:00:01")
	requireString(t, entry, "network_id", "net-1")
	requireString(t, entry, "querier_address", "192.168.1.2")
	var interval big.Float
	if err := entry["query_interval"].As(&interval); err != nil || interval.Cmp(big.NewFloat(125)) != 0 {
		t.Errorf("querier_addresses[0].query_interval = %v, want 125", entry["query_interval"])
	}
}

// TestIgmpSnoopingOmittedQuerierSettingsPlanNoChange: after that refresh, the
// unchanged configuration plans no change at all.
func TestIgmpSnoopingOmittedQuerierSettingsPlanNoChange(t *testing.T) {
	controller := newIgmpSnoopingController()
	p := newSettingProtocol(t, controller.serve(t))
	state := refreshedState(t, p)

	config := p.config(t, existingConfig())
	plan := p.plan(t, state, p.proposed(t, state, nil), config)

	planned, err := plan.PlannedState.Unmarshal(p.typ)
	if err != nil {
		t.Fatalf("decode the plan: %v", err)
	}
	prior, err := state.Unmarshal(p.typ)
	if err != nil {
		t.Fatalf("decode the state: %v", err)
	}
	if !planned.Equal(prior) {
		diffs, _ := prior.Diff(planned)
		t.Errorf("an unchanged configuration planned a change: %v", diffs)
	}
	if len(controller.puts) != 0 {
		t.Errorf("planning wrote to the controller: %v", controller.puts)
	}
}

// TestIgmpSnoopingOmittedQuerierFieldsStayOffTheWire: when the configuration
// changes something else in the section, the querier settings it never names
// are not sent, so the controller keeps them and they read back unchanged.
func TestIgmpSnoopingOmittedQuerierFieldsStayOffTheWire(t *testing.T) {
	controller := newIgmpSnoopingController()
	p := newSettingProtocol(t, controller.serve(t))
	state := refreshedState(t, p)

	set := existingConfig()
	set["enabled"] = tftypes.NewValue(tftypes.Bool, false)
	config := p.config(t, set)
	plan := p.plan(t, state, p.proposed(t, state, map[string]tftypes.Value{"enabled": set["enabled"]}), config)
	after := p.apply(t, state, config, plan)

	if len(controller.puts) != 1 {
		t.Fatalf("apply sent %d PUT(s), want 1", len(controller.puts))
	}
	sent := slices.Sorted(maps.Keys(controller.puts[0]))
	// network_ids carries UseStateForUnknown, so its stored value rides along;
	// that predates the querier attributes.
	want := []string{"enabled", "key", "network_ids"}
	if !slices.Equal(sent, want) {
		t.Errorf("PUT body named %v, want exactly %v", sent, want)
	}

	igmp := p.igmpAttrs(t, after)
	requireString(t, igmp, "failover_querier", "aa:bb:cc:00:00:02")
	requireString(t, igmp, "primary_querier", "aa:bb:cc:00:00:01")
	requireString(t, igmp, "querier_mode", "PRIMARY_AND_FAILOVER")
}

// TestIgmpSnoopingConfiguredQuerierFieldsAreSent: a configuration that sets
// the querier gets it written.
func TestIgmpSnoopingConfiguredQuerierFieldsAreSent(t *testing.T) {
	controller := newIgmpSnoopingController()
	p := newSettingProtocol(t, controller.serve(t))
	state := refreshedState(t, p)

	set := existingConfig()
	set["querier_mode"] = tftypes.NewValue(tftypes.String, "OFF")
	set["primary_querier"] = tftypes.NewValue(tftypes.String, "aa:bb:cc:00:00:03")
	config := p.config(t, set)
	plan := p.plan(t, state, p.proposed(t, state, map[string]tftypes.Value{
		"querier_mode":    set["querier_mode"],
		"primary_querier": set["primary_querier"],
	}), config)
	after := p.apply(t, state, config, plan)

	if len(controller.puts) != 1 {
		t.Fatalf("apply sent %d PUT(s), want 1", len(controller.puts))
	}
	body := controller.puts[0]
	for name, want := range map[string]string{
		"querier_mode":    `"OFF"`,
		"primary_querier": `"aa:bb:cc:00:00:03"`,
	} {
		if got := string(body[name]); got != want {
			t.Errorf("PUT body %s = %s, want %s", name, got, want)
		}
	}
	if _, ok := body["failover_querier"]; ok {
		t.Error("PUT body carries failover_querier, which the configuration never named")
	}

	igmp := p.igmpAttrs(t, after)
	requireString(t, igmp, "querier_mode", "OFF")
	requireString(t, igmp, "primary_querier", "aa:bb:cc:00:00:03")
	requireString(t, igmp, "failover_querier", "aa:bb:cc:00:00:02")
}

// TestIgmpSnoopingImportLeavesSectionNull: import claims no section, so the
// read after it leaves igmp_snooping null even though the controller holds
// querier settings, and nothing is written.
func TestIgmpSnoopingImportLeavesSectionNull(t *testing.T) {
	controller := newIgmpSnoopingController()
	p := newSettingProtocol(t, controller.serve(t))

	imported, err := p.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{
		TypeName: "unifi_setting",
		ID:       "default",
	})
	if err != nil {
		t.Fatalf("ImportResourceState: %v", err)
	}
	requireNoProtoErrors(t, "ImportResourceState", imported.Diagnostics)
	if len(imported.ImportedResources) != 1 {
		t.Fatalf("import produced %d resource(s), want 1", len(imported.ImportedResources))
	}

	state := p.read(t, imported.ImportedResources[0].State)
	if section := p.decode(t, state)["igmp_snooping"]; !section.IsNull() {
		t.Errorf("igmp_snooping after import and read = %v, want null", section)
	}
	if len(controller.puts) != 0 {
		t.Errorf("import wrote to the controller: %v", controller.puts)
	}
}

// TestIgmpSnoopingSchemaCarriesEveryField pins all fifteen of
// settings.IgmpSnooping's fields as Optional+Computed attributes, so the
// section can hold whatever the controller stores.
func TestIgmpSnoopingSchemaCarriesEveryField(t *testing.T) {
	section := igmpSnoopingNestedSchema(context.Background())
	for _, name := range []string{
		"auto_unknown_traffic_handling", "enabled", "failover_querier",
		"fastleave_for_network_ids", "flood_known_protocols",
		"flood_unknown_multicast_for_network_ids", "forward_unknown_mcast_router_ports",
		"network_ids", "primary_querier", "querier_addresses", "querier_mode",
		"querier_subscription_mode", "querier_switches", "subscription_mode", "switches",
	} {
		attr, ok := section.Attributes[name]
		if !ok {
			t.Errorf("igmp_snooping has no %q attribute", name)
			continue
		}
		if !attr.IsOptional() || !attr.IsComputed() {
			t.Errorf("igmp_snooping.%s must be Optional+Computed", name)
		}
	}
}

// TestIgmpSnoopingWriteErrorNamesTheFix: the controller's refusal of
// PRIMARY_AND_FAILOVER without a primary querier comes back saying which
// attribute to set, with the controller's own code kept.
func TestIgmpSnoopingWriteErrorNamesTheFix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.1.61"}}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"meta":{"rc":"error","msg":"` + igmpSnoopingNoPrimaryQuerier + `"},"data":[]}`))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	_, err = igmpSnoopingKitBackend(api).UpdateFields(
		context.Background(), "default", &settings.IgmpSnooping{Enabled: true}, "enabled")
	if err == nil {
		t.Fatal("UpdateFields succeeded against a refusing controller")
	}
	for _, want := range []string{"igmp_snooping.primary_querier", `querier_mode = "OFF"`, igmpSnoopingNoPrimaryQuerier} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

// TestCheckImportedSectionNull proves the acceptance test's import check can
// fail: it refuses a state carrying any attribute under the section.
func TestCheckImportedSectionNull(t *testing.T) {
	check := checkImportedSectionNull("igmp_snooping")
	clean := &terraform.InstanceState{Attributes: map[string]string{"id": "default", "site": "default"}}
	if err := check([]*terraform.InstanceState{clean}); err != nil {
		t.Errorf("a state with no igmp_snooping attribute was refused: %v", err)
	}
	hydrated := &terraform.InstanceState{Attributes: map[string]string{
		"id": "default", "igmp_snooping.querier_mode": "PRIMARY_AND_FAILOVER",
	}}
	if err := check([]*terraform.InstanceState{hydrated}); err == nil {
		t.Error("a state carrying igmp_snooping.querier_mode passed the null check")
	}
}
