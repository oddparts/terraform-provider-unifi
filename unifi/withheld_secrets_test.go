package unifi

// A view-only login is answered without secret fields. These drive each
// resource's Read against a fake controller that leaves them out.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
)

const withheldID = "0123456789abcdef01234567"

// withheldFile gives withheldKey as each secret of its tunnel. A file whose key
// was rotated no longer describes the tunnel, so it has no rotated value.
var withheldFile = base64.StdEncoding.EncodeToString([]byte("[Interface]\nPrivateKey = " + withheldKey +
	"\n[Peer]\nPublicKey = YW4gZXhhbXBsZSBwZWVyIGtleSBvZiAzMiBieXRlcyE=\nPresharedKey = " + withheldKey + "\nEndpoint = 192.0.2.10:51820\n"))

// Secret values in a record and its state, each with the value a rotation
// outside Terraform would show. The WireGuard keys must be real base64.
var withheldRotations = map[string]string{
	"sec-a": "new-a", "sec-b": "new-b", "sec-c": "new-c", "sec-d": "new-d",
	"sec-e": "new-e", "sec-f": "new-f", "sec-g": "new-g", "sec-h": "new-h",
	"WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg=": "YIpJMGPqOvBlFRYHXqbGRoFVKAVP4Q9DMr9nQJkPzUA=",
}

const withheldKey = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="

type withheldCase struct {
	resource func() resource.Resource
	// state is the prior state's JSON, beyond id and site.
	state string
	// record is what a controller answers an administrator.
	record string
	// secrets are the sensitive values in state after a read of record.
	secrets map[string]string
	// unread are secrets Read never takes from the controller.
	unread []string
	// emptyClears are secrets an explicit "" clears.
	emptyClears []string
	// imported is what an import with secrets withheld holds; usually nothing.
	imported map[string]string
}

func withheldSettingCase(section, record string, secrets map[string]string) withheldCase {
	state := map[string]any{}
	for path, value := range secrets {
		state[strings.TrimPrefix(path, section+".")] = value
	}
	encoded, err := json.Marshal(map[string]any{section: state})
	if err != nil {
		panic(err)
	}
	return withheldCase{resource: NewSettingResource, state: string(encoded), record: record, secrets: secrets}
}

func withheldCases() map[string]withheldCase {
	guest := map[string]string{}
	guestRecord := []string{`"key":"guest_access"`, `"_id":"` + withheldID + `"`}
	for _, name := range []string{
		"authorize_loginid", "authorize_transactionkey", "facebook_app_secret", "google_client_secret",
		"ippay_terminalid", "merchantwarrior_apikey", "merchantwarrior_apipassphrase",
		"merchantwarrior_merchantuuid", "password", "paypal_password", "paypal_signature", "paypal_username",
		"quickpay_agreementid", "quickpay_apikey", "quickpay_merchantid", "stripe_api_key",
		"wechat_app_secret", "wechat_secret_key",
	} {
		guest["guest_access."+name] = "sec-a"
		guestRecord = append(guestRecord, `"x_`+name+`":"sec-a"`)
	}
	radius := `{"_id":"` + withheldID + `","name":"r",
		"acct_servers":[{"ip":"192.0.2.1","port":1813,"x_secret":"sec-a"},{"ip":"192.0.2.2","port":1813,"x_secret":"sec-b"}],
		"auth_servers":[{"ip":"192.0.2.1","port":1812,"x_secret":"sec-c"},{"ip":"192.0.2.2","port":1812,"x_secret":"sec-d"}]}`
	ovpn := map[string]string{}
	ovpnRecord := []string{}
	for i, name := range []string{
		"auth_key", "ca_crt", "ca_key", "dh_key", "server_crt", "server_key", "shared_client_crt", "shared_client_key",
	} {
		value := "sec-" + string(rune('a'+i))
		ovpn["openvpn."+name] = value
		ovpnRecord = append(ovpnRecord, `"x_`+name+`":"`+value+`"`)
	}
	user := withheldCase{
		resource: NewRadiusUserResource,
		state:    `{"password":"sec-a"}`,
		record:   `{"_id":"` + withheldID + `","name":"u","x_password":"sec-a"}`,
		secrets:  map[string]string{"password": "sec-a"},
	}
	account := user
	account.resource = NewDeprecatedAccountResource
	return map[string]withheldCase{
		"radius_user": user,
		"account":     account,
		"device": {
			resource: NewDeviceFrameworkResource,
			state:    `{"mac":"00:11:22:33:44:55","x_baresip_password":"sec-a"}`,
			record: `{"_id":"` + withheldID + `","mac":"00:11:22:33:44:55","adopted":true,"state":1,
				"x_baresip_password":"sec-a"}`,
			secrets: map[string]string{"x_baresip_password": "sec-a"},
			// Optional, and already "" for an administrator with none set.
			imported: map[string]string{"x_baresip_password": ""},
		},
		"dynamic_dns": {
			resource: NewDynamicDNSResource,
			state:    `{"password":"sec-a"}`,
			record:   `{"_id":"` + withheldID + `","service":"dyndns","host_name":"h","x_password":"sec-a"}`,
			secrets:  map[string]string{"password": "sec-a"},
		},
		"bgp": {
			resource:    NewBGPResource,
			state:       `{"config":"sec-a"}`,
			record:      `{"_id":"` + withheldID + `","enabled":true,"frr_bgpd_config":"sec-a"}`,
			secrets:     map[string]string{"config": "sec-a"},
			emptyClears: []string{"config"},
		},
		"hotspot_op": {
			resource: NewHotspotOpResource,
			state:    `{"password":"sec-a"}`,
			record:   `{"_id":"` + withheldID + `","name":"o","x_password":"sec-a"}`,
			secrets:  map[string]string{"password": "sec-a"},
		},
		"ospf_router": {
			resource: NewOspfRouterResource,
			state:    `{}`,
			record: `{"_id":"` + withheldID + `","interfaces":[
				{"network_id":"net-a","plain_text_authentication_key":"sec-a","md5_authentication_keys":[{"id":1,"key":"sec-b"}]},
				{"network_id":"net-b","plain_text_authentication_key":"sec-c","md5_authentication_keys":[{"id":1,"key":"sec-d"}]}]}`,
			secrets: map[string]string{
				"interfaces[0].plain_text_authentication_key":  "sec-a",
				"interfaces[0].md5_authentication_keys[0].key": "sec-b",
				"interfaces[1].plain_text_authentication_key":  "sec-c",
				"interfaces[1].md5_authentication_keys[0].key": "sec-d",
			},
		},
		"radius_profile": {
			resource: NewRadiusProfileResource,
			state:    `{}`,
			record:   radius,
			secrets: map[string]string{
				"acct_server[0].secret": "sec-a", "acct_server[1].secret": "sec-b",
				"auth_server[0].secret": "sec-c", "auth_server[1].secret": "sec-d",
			},
		},
		"setting.radius": withheldSettingCase("radius",
			`{"_id":"`+withheldID+`","key":"radius","x_secret":"sec-a"}`,
			map[string]string{"radius.secret": "sec-a"}),
		"setting.snmp": withheldSettingCase("snmp",
			`{"_id":"`+withheldID+`","key":"snmp","community":"sec-a","x_password":"sec-b"}`,
			map[string]string{"snmp.community": "sec-a", "snmp.password": "sec-b"}),
		"setting.guest_access": withheldSettingCase("guest_access", "{"+strings.Join(guestRecord, ",")+"}", guest),
		"setting.mgmt": func() withheldCase {
			c := withheldSettingCase("mgmt", `{"_id":"`+withheldID+`","key":"mgmt","x_ssh_password":"sec-a"}`,
				map[string]string{"mgmt.ssh_password": "sec-a"})
			c.unread = []string{"mgmt.ssh_password"}
			return c
		}(),
		"site_to_site_vpn": {
			resource: NewSiteToSiteVPNResource,
			state:    `{"pre_shared_key":"sec-a"}`,
			record: `{"_id":"` + withheldID + `","name":"s","purpose":"site-vpn","vpn_type":"ipsec-vpn",
				"x_ipsec_pre_shared_key":"sec-a"}`,
			secrets: map[string]string{"pre_shared_key": "sec-a"},
		},
		"vpn_client": {
			resource: NewVPNClientResource,
			state:    `{"wireguard":{"private_key":"` + withheldKey + `","preshared_key":"sec-a"}}`,
			record: `{"_id":"` + withheldID + `","name":"c","purpose":"vpn-client","vpn_type":"wireguard-client",
				"wireguard_client_mode":"manual","x_wireguard_private_key":"` + withheldKey + `",
				"wireguard_client_preshared_key_enabled":true,"wireguard_client_preshared_key":"sec-a",
				"wireguard_client_peer_public_key":"sec-b"}`,
			secrets: map[string]string{
				"wireguard.private_key": withheldKey, "wireguard.preshared_key": "sec-a",
				"wireguard.peer.public_key": "sec-b",
			},
			emptyClears: []string{"wireguard.private_key", "wireguard.preshared_key"},
		},
		"vpn_client.file": {
			resource: NewVPNClientResource,
			state:    `{"wireguard":{"configuration":{"content":"` + withheldFile + `","filename":"wg.conf"}}}`,
			record: `{"_id":"` + withheldID + `","name":"c","purpose":"vpn-client","vpn_type":"wireguard-client",
				"wireguard_client_mode":"manual","wireguard_client_peer_ip":"192.0.2.10","wireguard_client_peer_port":51820,
				"wireguard_client_peer_public_key":"YW4gZXhhbXBsZSBwZWVyIGtleSBvZiAzMiBieXRlcyE=","x_wireguard_private_key":"` + withheldKey + `",
				"wireguard_client_preshared_key_enabled":true,"wireguard_client_preshared_key":"` + withheldKey + `"}`,
			secrets:  map[string]string{"wireguard.configuration.content": withheldFile},
			imported: map[string]string{"wireguard.peer.public_key": "YW4gZXhhbXBsZSBwZWVyIGtleSBvZiAzMiBieXRlcyE="},
		},
		"vpn_server.wireguard": {
			resource: NewVPNServerResource,
			state:    `{}`,
			record: `{"_id":"` + withheldID + `","name":"w","purpose":"remote-user-vpn","vpn_type":"wireguard-server",
				"x_wireguard_private_key":"` + withheldKey + `"}`,
			secrets:     map[string]string{"wireguard.private_key": withheldKey},
			emptyClears: []string{"wireguard.private_key"},
		},
		"vpn_server.l2tp": {
			resource: NewVPNServerResource,
			state:    `{}`,
			record: `{"_id":"` + withheldID + `","name":"l","purpose":"remote-user-vpn","vpn_type":"l2tp-server",
				"x_ipsec_pre_shared_key":"sec-a"}`,
			secrets:     map[string]string{"l2tp.pre_shared_key": "sec-a"},
			emptyClears: []string{"l2tp.pre_shared_key"},
		},
		"vpn_server.openvpn": {
			resource: NewVPNServerResource,
			state:    `{}`,
			record: `{"_id":"` + withheldID + `","name":"o","purpose":"remote-user-vpn","vpn_type":"openvpn-server",` +
				strings.Join(ovpnRecord, ",") + `}`,
			secrets:     ovpn,
			emptyClears: slices.Collect(maps.Keys(ovpn)),
		},
		"wireguard_peer": {
			resource: NewWireguardPeerResource,
			state:    `{"network_id":"net-a"}`,
			record: `{"_id":"` + withheldID + `","name":"p","network_id":"net-a","preshared_key":"sec-a",
				"public_key":"k","interface_ip":"192.0.2.2"}`,
			secrets:     map[string]string{"preshared_key": "sec-a"},
			emptyClears: []string{"preshared_key"},
		},
		"wlan": {
			resource: NewWLANFrameworkResource,
			state:    `{"passphrase":"sec-a"}`,
			record: `{"_id":"` + withheldID + `","name":"w","security":"wpapsk","x_passphrase":"sec-a",
				"private_preshared_keys_enabled":true,"private_preshared_keys":[
				{"networkconf_id":"net-a","password":"sec-b"},{"networkconf_id":"net-b","password":"sec-c"}]}`,
			secrets: map[string]string{
				"passphrase": "sec-a", "private_preshared_keys[0].password": "sec-b",
				"private_preshared_keys[1].password": "sec-c",
			},
		},
	}
}

// withheldRecord rewrites every secret in the record; keep=false drops the
// key, as the controller does for a view-only login.
func withheldRecord(t *testing.T, record string, to func(string) (string, bool), reverse bool) string {
	t.Helper()
	var walk func(any) any
	walk = func(value any) any {
		switch v := value.(type) {
		case map[string]any:
			for name, member := range v {
				if s, ok := member.(string); ok {
					if _, secret := withheldRotations[s]; secret {
						if replaced, keep := to(s); keep {
							v[name] = replaced
						} else {
							delete(v, name)
						}
						continue
					}
				}
				v[name] = walk(member)
			}
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
			if reverse {
				slices.Reverse(v)
			}
		}
		return value
	}
	var decoded any
	if err := json.Unmarshal([]byte(record), &decoded); err != nil {
		t.Fatalf("record: %v", err)
	}
	out, err := json.Marshal(walk(decoded))
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	return string(out)
}

type withheldHarness struct {
	resource resource.Resource
	schema   resource.SchemaResponse
	record   string
}

func newWithheldHarness(t *testing.T, newResource func() resource.Resource) *withheldHarness {
	t.Helper()
	h := &withheldHarness{resource: newResource()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/":
		case strings.HasSuffix(req.URL.Path, "/status"):
			fmt.Fprint(w, `{"meta":{"server_version":"10.4.57"}}`)
		case strings.HasSuffix(req.URL.Path, "/apgroups"):
			fmt.Fprint(w, `[]`)
		case strings.Contains(req.URL.Path, "/v2/api/") && strings.Contains(req.URL.Path, "/wireguard/"):
			fmt.Fprintf(w, `[%s]`, h.record)
		case strings.Contains(req.URL.Path, "/v2/api/") && strings.Contains(req.URL.Path, "/ospf"),
			strings.HasSuffix(req.URL.Path, "/bgp/config"):
			fmt.Fprintf(w, `[%s]`, h.record)
		default:
			fmt.Fprintf(w, `{"meta":{"rc":"ok"},"data":[%s]}`, h.record)
		}
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	configurable, ok := h.resource.(resource.ResourceWithConfigure)
	if !ok {
		t.Fatalf("%T is not configurable", h.resource)
	}
	var configured resource.ConfigureResponse
	configurable.Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &Client{ApiClient: api, Site: "default"}}, &configured)
	h.resource.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	return h
}

func (h *withheldHarness) state(t *testing.T, extra string) tfsdk.State {
	t.Helper()
	values := map[string]any{}
	if err := json.Unmarshal([]byte(extra), &values); err != nil {
		t.Fatalf("state: %v", err)
	}
	values["id"], values["site"] = withheldID, "default"
	encoded, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	raw, err := tfprotov6.RawState{JSON: encoded}.Unmarshal(h.schema.Schema.Type().TerraformType(context.Background()))
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	return tfsdk.State{Raw: raw, Schema: h.schema.Schema}
}

func (h *withheldHarness) read(t *testing.T, prior tfsdk.State, record string) tfsdk.State {
	t.Helper()
	h.record = record
	identity := resource.IdentitySchemaResponse{}
	withIdentity, ok := h.resource.(resource.ResourceWithIdentity)
	req := resource.ReadRequest{State: prior}
	resp := resource.ReadResponse{State: prior}
	if ok {
		withIdentity.IdentitySchema(context.Background(), resource.IdentitySchemaRequest{}, &identity)
		resp.Identity = &tfsdk.ResourceIdentity{
			Schema: identity.IdentitySchema,
			Raw:    tftypes.NewValue(identity.IdentitySchema.Type().TerraformType(context.Background()), nil),
		}
	}
	h.resource.Read(context.Background(), req, &resp)
	if resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
		t.Fatalf("Read: %v (removed: %v)", resp.Diagnostics, resp.State.Raw.IsNull())
	}
	return resp.State
}

// sensitiveValues lists every known sensitive string in state by its path.
func sensitiveValues(t *testing.T, state tfsdk.State) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := tftypes.Walk(state.Raw, func(at *tftypes.AttributePath, value tftypes.Value) (bool, error) {
		if !value.Type().Is(tftypes.String) || value.IsNull() {
			return true, nil
		}
		attribute, err := state.Schema.AttributeAtTerraformPath(context.Background(), at)
		if err != nil || !attribute.IsSensitive() {
			return true, nil //nolint:nilerr // not an attribute, so not a secret
		}
		var name strings.Builder
		for _, step := range at.Steps() {
			switch s := step.(type) {
			case tftypes.AttributeName:
				if name.Len() > 0 {
					name.WriteString(".")
				}
				name.WriteString(string(s))
			case tftypes.ElementKeyInt:
				fmt.Fprintf(&name, "[%d]", s)
			}
		}
		var s string
		if err := value.As(&s); err != nil {
			return false, err
		}
		out[name.String()] = s
		return true, nil
	})
	if err != nil {
		t.Fatalf("walk state: %v", err)
	}
	return out
}

func TestReadKeepsSecretsTheControllerWithholds(t *testing.T) {
	for name, c := range withheldCases() {
		t.Run(name, func(t *testing.T) {
			h := newWithheldHarness(t, c.resource)
			full := h.read(t, h.state(t, c.state), c.record)
			if got := sensitiveValues(t, full); !maps.Equal(got, c.secrets) {
				t.Fatalf("administrator read: secrets %v, want %v", got, c.secrets)
			}
			absent := withheldRecord(t, c.record, func(string) (string, bool) { return "", false }, false)

			t.Run("withheld", func(t *testing.T) {
				got := h.read(t, full, absent)
				if !got.Raw.Equal(full.Raw) {
					diffs, _ := full.Raw.Diff(got.Raw)
					t.Errorf("read differs from prior state: %v", diffs)
				}
			})
			t.Run("rotated", func(t *testing.T) {
				got := sensitiveValues(t, h.read(t, full, withheldRecord(t, c.record,
					func(s string) (string, bool) { return withheldRotations[s], true }, false)))
				for path, value := range c.secrets {
					if !slices.Contains(c.unread, path) {
						value = withheldRotations[value]
					}
					if got[path] != value {
						t.Errorf("%s = %q, want %q", path, got[path], value)
					}
				}
			})
			t.Run("cleared", func(t *testing.T) {
				got := sensitiveValues(t, h.read(t, full,
					withheldRecord(t, c.record, func(string) (string, bool) { return "", true }, false)))
				for _, path := range c.emptyClears {
					if got[path] != "" {
						t.Errorf("%s = %q, want it cleared", path, got[path])
					}
				}
			})
			t.Run("import", func(t *testing.T) {
				if got := sensitiveValues(t, h.read(t, h.state(t, `{`+withheldImportState(c)+`}`), absent)); !maps.Equal(got, c.imported) {
					t.Errorf("import holds %v, want %v", got, c.imported)
				}
			})
		})
	}
}

// Import knows only the id, plus the parent network for a WireGuard peer.
func withheldImportState(c withheldCase) string {
	if strings.Contains(c.state, `"network_id"`) {
		return `"network_id":"net-a"`
	}
	return ""
}

// Secrets follow their element, not its position.
func TestReadMatchesWithheldSecretsByElement(t *testing.T) {
	want := map[string]map[string]string{
		"radius_profile": {
			"acct_server[0].secret": "sec-b", "acct_server[1].secret": "sec-a",
			"auth_server[0].secret": "sec-d", "auth_server[1].secret": "sec-c",
		},
		"ospf_router": {
			"interfaces[0].plain_text_authentication_key":  "sec-c",
			"interfaces[0].md5_authentication_keys[0].key": "sec-d",
			"interfaces[1].plain_text_authentication_key":  "sec-a",
			"interfaces[1].md5_authentication_keys[0].key": "sec-b",
		},
	}
	for name, secrets := range want {
		t.Run(name, func(t *testing.T) {
			c := withheldCases()[name]
			h := newWithheldHarness(t, c.resource)
			full := h.read(t, h.state(t, c.state), c.record)
			got := sensitiveValues(t, h.read(t, full,
				withheldRecord(t, c.record, func(string) (string, bool) { return "", false }, true)))
			if !maps.Equal(got, secrets) {
				t.Errorf("reordered: %v, want %v", got, secrets)
			}
		})
	}
}

// An element with a new identity takes no other element's secret.
func TestReadLeavesAnUnmatchedElementWithoutASecret(t *testing.T) {
	c := withheldCases()["radius_profile"]
	h := newWithheldHarness(t, c.resource)
	full := h.read(t, h.state(t, c.state), c.record)
	moved := strings.ReplaceAll(c.record, "192.0.2.2", "192.0.2.9")
	got := sensitiveValues(t, h.read(t, full,
		withheldRecord(t, moved, func(string) (string, bool) { return "", false }, false)))
	if got["auth_server[0].secret"] != "sec-c" || got["auth_server[1].secret"] != "" {
		t.Errorf("secrets %v, want the first kept and the moved server's empty", got)
	}
}

// Every sensitive attribute of every resource has a case above.
func TestEveryResourceSecretHasAWithheldCase(t *testing.T) {
	ctx := context.Background()
	covered := map[string]bool{}
	for name, c := range withheldCases() {
		base, _, _ := strings.Cut(name, ".")
		for path := range c.secrets {
			for strings.Contains(path, "[") {
				before, after, _ := strings.Cut(path, "[")
				_, after, _ = strings.Cut(after, "]")
				path = before + after
			}
			covered["unifi_"+base+" "+path] = true
		}
	}
	raw, err := json.Marshal(buildSchemaSnapshot(ctx, t))
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Resources map[string]struct {
			Attributes map[string]struct {
				Sensitive bool `json:"sensitive"`
				WriteOnly bool `json:"write_only"`
			} `json:"attributes"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	found := 0
	for resourceName, served := range snapshot.Resources {
		for path, attribute := range served.Attributes {
			if !attribute.Sensitive || attribute.WriteOnly {
				continue
			}
			found++
			if !covered[resourceName+" "+path] {
				t.Errorf("%s %s has no withheld-secret case", resourceName, path)
			}
		}
	}
	if found == 0 {
		t.Fatal("the snapshot shows no sensitive attribute")
	}
}

// A key added in the UI changes the list's length, so each stored password
// follows its network and the new one has none.
func TestReadKeepsPrivatePresharedKeysBesideANewOne(t *testing.T) {
	c := withheldCases()["wlan"]
	h := newWithheldHarness(t, c.resource)
	full := h.read(t, h.state(t, c.state), c.record)
	added := strings.Replace(c.record, `"private_preshared_keys":[`,
		`"private_preshared_keys":[{"networkconf_id":"net-c"},`, 1)
	got := sensitiveValues(t, h.read(t, full,
		withheldRecord(t, added, func(string) (string, bool) { return "", false }, false)))
	want := map[string]string{
		"passphrase":                         "sec-a",
		"private_preshared_keys[1].password": "sec-b",
		"private_preshared_keys[2].password": "sec-c",
	}
	if !maps.Equal(got, want) {
		t.Errorf("secrets %v, want %v", got, want)
	}
}
