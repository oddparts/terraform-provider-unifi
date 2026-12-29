package unifi

// The surface package is generated from policy. These tests hold it to what
// the provider serves and does.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/surface"
	ui "oddparts.dev/go-unifi/unifi"
)

func surfaceResource(t *testing.T, typeName string) surface.Resource {
	t.Helper()
	for _, r := range surface.Resources {
		if r.Type == typeName {
			return r
		}
	}
	t.Fatalf("surface has no %s", typeName)
	return surface.Resource{}
}

func surfaceAttribute(t *testing.T, typeName, path string) surface.Attribute {
	t.Helper()
	for _, a := range surfaceResource(t, typeName).Attributes {
		if a.Path == path {
			return a
		}
	}
	t.Fatalf("surface %s has no %s", typeName, path)
	return surface.Attribute{}
}

// servedAttributes is every attribute path of every served resource.
func servedAttributes(t *testing.T) map[string]map[string]*tfprotov6.SchemaAttribute {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		t.Fatal(err)
	}
	served, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]*tfprotov6.SchemaAttribute{}
	for name, schema := range served.ResourceSchemas {
		paths := map[string]*tfprotov6.SchemaAttribute{}
		var walk func(string, []*tfprotov6.SchemaAttribute)
		walk = func(prefix string, attributes []*tfprotov6.SchemaAttribute) {
			for _, a := range attributes {
				paths[prefix+a.Name] = a
				if a.NestedType != nil {
					walk(prefix+a.Name+".", a.NestedType.Attributes)
				}
			}
		}
		var block func(string, *tfprotov6.SchemaBlock)
		block = func(prefix string, b *tfprotov6.SchemaBlock) {
			walk(prefix, b.Attributes)
			for _, nested := range b.BlockTypes {
				paths[prefix+nested.TypeName] = &tfprotov6.SchemaAttribute{Name: nested.TypeName}
				block(prefix+nested.TypeName+".", nested.Block)
			}
		}
		block("", schema.Block)
		out[name] = paths
	}
	return out
}

func TestSurfaceCoversEveryServedAttribute(t *testing.T) {
	served := servedAttributes(t)
	var types, listed []string
	for name := range served {
		types = append(types, name)
	}
	for _, r := range surface.Resources {
		listed = append(listed, r.Type)
	}
	slices.Sort(types)
	if !slices.Equal(types, listed) {
		t.Fatalf("surface lists\n%v\nbut the provider serves\n%v", listed, types)
	}

	for _, r := range surface.Resources {
		paths := served[r.Type]
		entries := map[string]surface.Attribute{}
		parents := map[string]bool{}
		for _, a := range r.Attributes {
			entries[a.Path] = a
			if _, ok := paths[a.Path]; !ok {
				t.Errorf("%s: surface names %q, which the schema does not have", r.Type, a.Path)
			}
			if len(a.Wire) > 0 && a.ProviderOnly {
				t.Errorf("%s: %q is both mapped and provider-only", r.Type, a.Path)
			}
			for i := range a.Path {
				if a.Path[i] == '.' {
					parents[a.Path[:i]] = true
				}
			}
		}
		for path := range paths {
			// An entry with no nested entries stands for everything below it.
			at := path
			for {
				if a, ok := entries[at]; ok {
					if at != path && (parents[at] || len(a.Wire) == 0 && !a.ProviderOnly) {
						t.Errorf("%s: %q is neither mapped nor marked provider-only", r.Type, path)
					}
					break
				}
				cut := strings.LastIndexByte(at, '.')
				if cut < 0 {
					t.Errorf("%s: %q is neither mapped nor marked provider-only", r.Type, path)
					break
				}
				at = at[:cut]
			}
		}
		for _, a := range r.Attributes {
			if len(a.Wire) == 0 && !a.ProviderOnly && !parents[a.Path] {
				t.Errorf("%s: %q has no wire, no members and is not provider-only", r.Type, a.Path)
			}
		}
	}
}

func TestSurfaceWriteOnlyMatchesSchema(t *testing.T) {
	for typeName, paths := range servedAttributes(t) {
		var want, got []string
		for path, a := range paths {
			if a.WriteOnly {
				want = append(want, path)
			}
		}
		for _, a := range surfaceResource(t, typeName).Attributes {
			if a.WriteOnlyFor == "" {
				continue
			}
			got = append(got, a.Path)
			if plain := paths[a.WriteOnlyFor]; plain == nil || !plain.Sensitive {
				t.Errorf("%s: %q is the write-only form of %q, which is not a sensitive attribute",
					typeName, a.Path, a.WriteOnlyFor)
			}
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(want, got) {
			t.Errorf("%s: write-only attributes: schema %v, surface %v", typeName, want, got)
		}
	}
}

// The hand-written descriptors say which wire each attribute really moves.
func TestSurfaceAgreesWithTheDescriptors(t *testing.T) {
	checked := 0
	for name, d := range loadDescriptors(t) {
		typeName, prefix := "unifi_"+d.TypeName, ""
		if section, ok := strings.CutPrefix(d.TypeName, "setting_"); ok {
			typeName, prefix = "unifi_setting", section+"."
		}
		// Data sources are not in surface.
		if strings.Contains(name, "data_source") {
			continue
		}
		r := surfaceResource(t, typeName)
		for _, field := range d.Fields {
			tag := d.ModelTags[field.Model]
			if tag == "" {
				t.Errorf("%s: no tfsdk tag for model member %q", name, field.Model)
				continue
			}
			path := prefix + tag
			var stated []string
			for _, a := range r.Attributes {
				if a.Path == path || strings.HasPrefix(a.Path, path+".") {
					stated = append(stated, a.Wire...)
				}
			}
			for _, wire := range field.wires() {
				checked++
				if !slices.ContainsFunc(stated, func(s string) bool {
					return s == wire || strings.HasPrefix(s, wire+".") || strings.HasSuffix(s, "."+wire)
				}) {
					t.Errorf("%s: the provider moves %q through %q; surface states %v", typeName, path, wire, stated)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no descriptor field was checked")
	}
}

const (
	surfaceTestID  = "0123456789abcdef01234567"
	surfaceTestMAC = "00:11:22:33:44:55"
)

// surfaceController records every path the provider asks for.
type surfaceController struct {
	mu    sync.Mutex
	paths []string
}

func (c *surfaceController) client(t *testing.T) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/":
			return
		case "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.0.0"}}`))
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/proxy/network")
		c.mu.Lock()
		c.paths = append(c.paths, path)
		c.mu.Unlock()
		if strings.HasPrefix(path, "/v2/") {
			// A v2 settings section is one object, not a list.
			if strings.Contains(path, "/settings/") {
				_, _ = w.Write([]byte(`{}`))
				return
			}
			_, _ = w.Write([]byte(`[]`))
			return
		}
		key := path[strings.LastIndexByte(path, '/')+1:]
		data := []map[string]any{{"_id": surfaceTestID, "mac": surfaceTestMAC, "key": key}}
		_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": data})
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	return &Client{ApiClient: api, Site: "default"}
}

func TestSurfaceImportIDsAndEndpoints(t *testing.T) {
	ctx := context.Background()
	for _, factory := range New().Resources(ctx) {
		r := factory()
		var metadata resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "unifi"}, &metadata)
		t.Run(metadata.TypeName, func(t *testing.T) {
			want := surfaceResource(t, metadata.TypeName)
			controller := &surfaceController{}
			var configured resource.ConfigureResponse
			checkedAs[resource.ResourceWithConfigure](t, r).Configure(
				ctx, resource.ConfigureRequest{ProviderData: controller.client(t)}, &configured)
			if configured.Diagnostics.HasError() {
				t.Fatal(configured.Diagnostics)
			}
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)

			handle := strings.NewReplacer("{id}", surfaceTestID, "{mac}", surfaceTestMAC,
				"{site}", "default", "{network_id}", surfaceTestID).Replace(want.ImportID)
			state := tfsdk.State{
				Schema: schema.Schema,
				Raw:    tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil),
			}
			imported := resource.ImportStateResponse{State: state}
			importer := checkedAs[resource.ResourceWithImportState](t, r)
			// wan also writes private state, which only the framework can supply.
			if wan, ok := r.(*wanKitResource); ok {
				importer = &wan.Resource
			}
			importer.ImportState(ctx, resource.ImportStateRequest{ID: handle}, &imported)
			if imported.Diagnostics.HasError() {
				t.Fatalf("import %q: %v", handle, imported.Diagnostics)
			}
			var id types.String
			if diags := imported.State.GetAttribute(ctx, path.Root("id"), &id); diags.HasError() {
				t.Fatal(diags)
			}
			wantID := surfaceTestID
			if want.ImportID == "{site}" {
				wantID = "default"
			}
			if id.ValueString() != wantID {
				t.Errorf("import %q gives id %q, want %q", handle, id.ValueString(), wantID)
			}

			// A setting section is read only when state holds it.
			if metadata.TypeName == "unifi_setting" {
				for _, section := range checkedAs[*settingResource](t, r).Sections {
					name := section.Name()
					object := checkedAs[types.ObjectType](t, schema.Schema.Attributes[name].GetType())
					if diags := imported.State.SetAttribute(ctx, path.Root(name),
						nullObject(t, object.AttrTypes, nil)); diags.HasError() {
						t.Fatal(diags)
					}
				}
			}
			// What Read finds does not matter here, only where it looks.
			read := resource.ReadResponse{State: imported.State}
			r.Read(ctx, resource.ReadRequest{State: imported.State}, &read)

			endpoint := strings.NewReplacer("{site}", "default", "{network_id}", surfaceTestID).Replace(want.Endpoint)
			at := regexp.MustCompile("/" + regexp.QuoteMeta(endpoint) + "(/|$)")
			controller.mu.Lock()
			defer controller.mu.Unlock()
			if !slices.ContainsFunc(controller.paths, at.MatchString) {
				t.Errorf("surface endpoint %q; the provider asked for %v", want.Endpoint, controller.paths)
			}
			if metadata.TypeName != "unifi_setting" {
				return
			}
			var asked, stated []string
			for _, p := range controller.paths {
				for _, at := range []string{"/get/setting/", "/settings/"} {
					if _, key, ok := strings.Cut(p, at); ok {
						asked = append(asked, key)
					}
				}
			}
			for _, a := range want.Attributes {
				if a.Section != "" {
					stated = append(stated, a.Section)
				}
			}
			slices.Sort(asked)
			slices.Sort(stated)
			asked, stated = slices.Compact(asked), slices.Compact(stated)
			if !slices.Equal(asked, stated) {
				t.Errorf("surface sections %v; the provider reads %v", stated, asked)
			}
		})
	}
}

// Attribute.Endpoint names another resource's collection, checked above.
func TestSurfaceAttributeEndpointsAreResourceEndpoints(t *testing.T) {
	var endpoints []string
	for _, r := range surface.Resources {
		endpoints = append(endpoints, r.Endpoint)
	}
	for _, r := range surface.Resources {
		for _, a := range r.Attributes {
			if a.Endpoint != "" && !slices.Contains(endpoints, a.Endpoint) {
				t.Errorf("%s: %q is on unknown endpoint %q", r.Type, a.Path, a.Endpoint)
			}
		}
	}
}

func TestSurfaceMatchAgreesWithTheProvider(t *testing.T) {
	ctx := context.Background()
	check := func(typeName, key string, got ...string) {
		t.Helper()
		want := slices.Clone(surfaceResource(t, typeName).Match[key])
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(want, got) {
			t.Errorf("%s: surface matches %s %v, the provider uses %v", typeName, key, want, got)
		}
	}

	var served resource.SchemaResponse
	NewNetworkResource().Schema(ctx, resource.SchemaRequest{}, &served)
	var accepted []string
	for _, v := range checkedAs[rschema.StringAttribute](t, served.Schema.Attributes["purpose"]).Validators {
		for _, m := range regexp.MustCompile(`"([a-z-]+)"`).FindAllStringSubmatch(v.Description(ctx), -1) {
			accepted = append(accepted, m[1])
		}
	}
	check("unifi_network", "purpose", accepted...)

	check("unifi_wan", "purpose", wanKitSpec().New().Purpose)
	check("unifi_site_to_site_vpn", "purpose", siteToSiteVPNKitSpec().New().Purpose)
	client := vpnClientKitSpec().New()
	check("unifi_vpn_client", "purpose", client.Purpose)
	check("unifi_vpn_client", "vpn_type", *client.VPNType)
	server := &ui.Network{}
	wireguard := vpnServerKitModel{Wireguard: nullObject(t, vpnServerWireguardModel{}.AttributeTypes(), nil)}
	if diags := vpnServerBeforeSendBody(ctx, &wireguard, server); diags.HasError() {
		t.Fatal(diags)
	}
	check("unifi_vpn_server", "purpose", server.Purpose)
}

func wireValue(t *testing.T, sdk any, wire string) any {
	t.Helper()
	raw, err := json.Marshal(sdk)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	for part := range strings.SplitSeq(wire, ".") {
		if list, ok := value.([]any); ok && len(list) > 0 {
			value = list[0]
		}
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[part]
	}
	return value
}

// nullObject builds an object of the given types, null but for set.
func nullObject(t *testing.T, attrTypes map[string]attr.Type, set map[string]attr.Value) types.Object {
	t.Helper()
	values := map[string]attr.Value{}
	for name, attrType := range attrTypes {
		null, err := attrType.ValueFromTerraform(context.Background(),
			tftypes.NewValue(attrType.TerraformType(context.Background()), nil))
		if err != nil {
			t.Fatal(err)
		}
		values[name] = null
		if v, ok := set[name]; ok {
			values[name] = v
		}
	}
	object, diags := types.ObjectValue(attrTypes, values)
	if diags.HasError() {
		t.Fatal(diags)
	}
	return object
}

// The attributes hand-written code stores somewhere their name does not say.
func TestSurfaceHandWrittenWires(t *testing.T) {
	ctx := context.Background()
	const secret = "surface-test-secret"
	assert := func(typeName, path string, sdk any, want any) {
		t.Helper()
		wires := surfaceAttribute(t, typeName, path).Wire
		if len(wires) != 1 {
			t.Fatalf("%s %s: wires %v", typeName, path, wires)
		}
		got := wireValue(t, sdk, wires[0])
		if list, ok := got.([]any); ok && len(list) == 1 {
			got = list[0]
		}
		if s, ok := got.(string); ok && path != "asn" && s == want {
			return
		}
		if s, ok := got.(string); ok && path == "asn" && strings.Contains(s, checkedAs[string](t, want)) {
			return
		}
		t.Errorf("%s: %q should reach wire %q; that holds %v", typeName, path, wires[0], got)
	}

	wlan := &ui.WLAN{}
	wlanModel := wlanKitModel{PassphraseWO: types.StringValue(secret)}
	wlanBeforeSend(ctx, &wlanModel, &wlanModel, wlanKitModel{}, wlan, nil)
	assert("unifi_wlan", "passphrase_wo", wlan, secret)

	schedule := nullObject(t, wlanScheduleModel{}.AttributeTypes(),
		map[string]attr.Value{"day_of_week": types.StringValue("mon")})
	scheduled := wlanKitModel{}
	scheduled.Schedule = types.ListValueMust(schedule.Type(ctx), []attr.Value{schedule})
	if diags := wlanScheduleToSDK(ctx, &scheduled, wlan); diags.HasError() {
		t.Fatal(diags)
	}
	assert("unifi_wlan", "schedule.day_of_week", wlan, "mon")

	tunnel := siteToSiteVPNKitSpec().New()
	s2s := s2sModel{PreSharedKeyWO: types.StringValue(secret)}
	siteToSiteVPNPreSharedKey(ctx, &s2s, &s2s, s2sModel{}, tunnel, nil)
	assert("unifi_site_to_site_vpn", "pre_shared_key_wo", tunnel, secret)

	network := vpnClientKitSpec().New()
	vpn := vpnClientKitModel{Wireguard: nullObject(t, wireguardModel{}.AttributeTypes(),
		map[string]attr.Value{"private_key_wo": types.StringValue(secret)})}
	if diags := vpnClientBeforeSend(ctx, &vpn, &vpn, vpnClientKitModel{}, network, nil); diags.HasError() {
		t.Fatal(diags)
	}
	assert("unifi_vpn_client", "wireguard.private_key_wo", network, secret)

	bgp := &ui.BGPConfig{}
	routing := bgpKitModel{ASN: types.Int64Value(65123), RouterID: types.StringValue("192.0.2.1")}
	routing.Peers = types.ListNull(types.ObjectType{AttrTypes: bgpPeersAttrTypes})
	if diags := bgpBeforeSend(ctx, &routing, &routing, bgpKitModel{}, bgp, nil); diags.HasError() {
		t.Fatal(diags)
	}
	assert("unifi_bgp", "asn", bgp, "65123")

	// tagged_networkconf_ids is the complement of what the wire holds.
	tagged := surfaceAttribute(t, "unifi_port_profile", "tagged_networkconf_ids")
	if tagged.ComplementOf != "excluded_networkconf_ids" ||
		!slices.Equal(tagged.Wire, surfaceAttribute(t, "unifi_port_profile", tagged.ComplementOf).Wire) {
		t.Errorf("tagged_networkconf_ids: %+v", tagged)
	}
	vlan := int64(10)
	networks := []ui.Network{
		{ID: "a", Purpose: ui.PurposeCorporate, VLAN: &vlan},
		{ID: "b", Purpose: ui.PurposeCorporate, VLAN: &vlan},
	}
	profile := &ui.PortProfile{TaggedVLANMgmt: "custom", ExcludedNetworkIDs: []string{"a"}}
	var profileModel ppModel
	if diags := setPortProfileTaggedNetworkState(ctx, profile, networks, &profileModel); diags.HasError() {
		t.Fatal(diags)
	}
	var got []string
	profileModel.TaggedNetworkconfIDs.ElementsAs(ctx, &got, false)
	if !slices.Equal(got, []string{"b"}) {
		t.Errorf("tagged networks with a excluded = %v, want the complement [b]", got)
	}
}

// Elements are paired with the controller's by the key surface names.
func TestSurfaceElementKeys(t *testing.T) {
	ctx := context.Background()
	var keyed []string
	for _, r := range surface.Resources {
		for _, a := range r.Attributes {
			if a.ElementKey != "" {
				keyed = append(keyed, r.Type+" "+a.Path+" "+a.ElementKey)
			}
		}
	}
	want := []string{"unifi_device port_override index", "unifi_device radio_table name"}
	if !slices.Equal(keyed, want) {
		t.Fatalf("keyed collections %v, want %v", keyed, want)
	}

	port := nullObject(t, portOverrideAttrTypes(), map[string]attr.Value{
		"index": types.Int64Value(2), "name": types.StringValue("old"),
	})
	first, second := int64(1), int64(2)
	ports, diags := deviceReconcilePortOverrides(ctx, types.SetValueMust(port.Type(ctx), []attr.Value{port}),
		[]ui.DevicePortOverrides{{PortIDX: &first, Name: "one"}, {PortIDX: &second, Name: "two"}})
	if diags.HasError() {
		t.Fatal(diags)
	}
	if name := checkedAs[types.Object](t, ports.Elements()[0]).Attributes()["name"]; !name.Equal(types.StringValue("two")) {
		t.Errorf("port_override paired by index reads name %v", name)
	}

	radio := nullObject(t, radioTableAttrTypes(), map[string]attr.Value{
		"name": types.StringValue("wifi1"), "radio": types.StringValue("ng"),
	})
	radios, diags := deviceReconcileRadioTable(ctx, types.ListValueMust(radio.Type(ctx), []attr.Value{radio}),
		[]ui.DeviceRadioTable{{Name: "wifi0", Radio: "ng"}, {Name: "wifi1", Radio: "na"}})
	if diags.HasError() {
		t.Fatal(diags)
	}
	if got := checkedAs[types.Object](t, radios.Elements()[0]).Attributes()["radio"]; !got.Equal(types.StringValue("na")) {
		t.Errorf("radio_table paired by name reads radio %v", got)
	}
}
