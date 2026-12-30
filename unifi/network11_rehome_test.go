package unifi

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// listServer answers every collection GET whose path contains fragment with
// body, a bare JSON array as the v2 endpoints return it.
func listServer(t *testing.T, fragment, body string) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.0.104"}}`))
		case strings.Contains(req.URL.Path, fragment):
			_, _ = w.Write([]byte(body))
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api
}

func TestFirewallZoneRehomeMatchesByName(t *testing.T) {
	api := listServer(t, "/firewall/zone",
		`[{"_id":"u-internal","name":"Internal"},{"_id":"u-iot","name":"IoT"}]`)
	rehome := firewallZoneRehome(api, &sync.Map{})
	zone, err := rehome(context.Background(), "default", &firewallZoneKitModel{Name: types.StringValue("IoT")})
	if err != nil || zone == nil || zone.ID != "u-iot" {
		t.Fatalf("got %+v, %v; want u-iot", zone, err)
	}
	zone, err = rehome(context.Background(), "default", &firewallZoneKitModel{Name: types.StringValue("Guest")})
	if err != nil || zone != nil {
		t.Errorf("unknown name: got %+v, %v; want no match", zone, err)
	}
}

func TestFirewallZoneRehomeRefusesADuplicateName(t *testing.T) {
	api := listServer(t, "/firewall/zone", `[{"_id":"u-1","name":"IoT"},{"_id":"u-2","name":"IoT"}]`)
	if zone, err := firewallZoneRehome(api, &sync.Map{})(context.Background(), "default",
		&firewallZoneKitModel{Name: types.StringValue("IoT")}); err == nil {
		t.Fatalf("two zones named IoT re-homed to %+v; want an error", zone)
	}
}

func TestDNSRecordRehomeMatchesKeyAndRecordTypeTogether(t *testing.T) {
	// The measured case: A and AAAA share a key.
	api := listServer(t, "/static-dns",
		`[{"_id":"u-a","key":"nas.lan","record_type":"A"},{"_id":"u-aaaa","key":"nas.lan","record_type":"AAAA"}]`)
	rehome := dnsRecordRehome(api)
	for recordType, want := range map[string]string{"A": "u-a", "AAAA": "u-aaaa"} {
		record, err := rehome(context.Background(), "default", &dnsRecordKitModel{
			Name: types.StringValue("nas.lan"), RecordType: types.StringValue(recordType),
		})
		if err != nil || record == nil || record.ID != want {
			t.Errorf("%s: got %+v, %v; want %s", recordType, record, err, want)
		}
	}
}

func TestPowerSupervisorRehomeMatchesByClientMAC(t *testing.T) {
	// This endpoint names its id "id", not "_id".
	api := listServer(t, "power",
		`[{"id":"u-ps","client_mac":"00:15:6d:00:00:09"},{"id":"u-other","client_mac":"00:15:6d:00:00:0a"}]`)
	supervisor, err := powerSupervisorRehome(api)(context.Background(), "default",
		&powerSupervisorKitModel{DeviceMAC: hwtypes.NewMACAddressValue("00:15:6D:00:00:09")})
	if err != nil || supervisor == nil || supervisor.ID != "u-ps" {
		t.Fatalf("got %+v, %v; want u-ps", supervisor, err)
	}
}

func TestAPGroupRehomeMatchesByName(t *testing.T) {
	api := listServer(t, "/apgroups",
		`[{"_id":"u-all","name":"All APs","attr_no_delete":true},{"_id":"u-office","name":"Office"}]`)
	group, err := apGroupRehome(api)(context.Background(), "default",
		&apGroupKitModel{Name: types.StringValue("Office")})
	if err != nil || group == nil || group.ID != "u-office" {
		t.Fatalf("got %+v, %v; want u-office", group, err)
	}
}

func TestSiteRehomeMatchesByShortName(t *testing.T) {
	api := listServer(t, "/self/sites", `{"meta":{"rc":"ok"},"data":[`+
		`{"_id":"u-default","name":"default","desc":"Default"},`+
		`{"_id":"u-lab","name":"lab1x2y3","desc":"Lab"}]}`)
	site, err := siteRehome(api)(context.Background(), "ignored",
		&siteKitModel{Name: types.StringValue("lab1x2y3")})
	if err != nil || site == nil || site.ID != "u-lab" {
		t.Fatalf("got %+v, %v; want u-lab", site, err)
	}
}

// The 11.0.104 shape: a GET of the server network by its old id answers under
// the new UUID, and the peers list is reached through that new id.
func wireguardRehomeServer(t *testing.T, peers string) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.0.104"}}`))
		case "/proxy/network/api/s/default/rest/networkconf/6b0947f8731748e9173c3196":
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[{"_id":"u-server","purpose":"remote-user-vpn","name":"wg"}]}`))
		case "/proxy/network/v2/api/site/default/wireguard/u-server/users":
			_, _ = w.Write([]byte(peers))
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api
}

func TestWireGuardPeerRehomeMatchesByPublicKeyUnderTheRehomedServer(t *testing.T) {
	api := wireguardRehomeServer(t,
		`[{"_id":"u-a","name":"phone","public_key":"KEY-A"},{"_id":"u-b","name":"phone","public_key":"KEY-B"}]`)
	peer, err := wireguardPeerRehome(api)(context.Background(), "default", &wireguardPeerKitModel{
		NetworkID: types.StringValue("6b0947f8731748e9173c3196"),
		Name:      types.StringValue("phone"),
		PublicKey: types.StringValue("KEY-B"),
	})
	if err != nil || peer == nil || peer.ID != "u-b" {
		t.Fatalf("got %+v, %v; want u-b (the name alone is shared)", peer, err)
	}
	if util.OrZero(peer.NetworkID) != "u-server" {
		t.Errorf("network_id = %q, want the server's new id u-server", util.OrZero(peer.NetworkID))
	}
}

func TestWireGuardPeerRehomeRefusesASharedName(t *testing.T) {
	api := wireguardRehomeServer(t, `[{"_id":"u-a","name":"phone"},{"_id":"u-b","name":"phone"}]`)
	if peer, err := wireguardPeerRehome(api)(context.Background(), "default", &wireguardPeerKitModel{
		NetworkID: types.StringValue("6b0947f8731748e9173c3196"),
		Name:      types.StringValue("phone"),
		PublicKey: types.StringNull(),
	}); err == nil {
		t.Fatalf("two peers named phone re-homed to %+v; want an error", peer)
	}
}

const (
	rehomeA, rehomeB       = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb"
	rehomeInternal         = "cccccccccccccccccccccccc"
	rehomeNetworkOld       = "dddddddddddddddddddddddd"
	rehomeNetworkOther     = "eeeeeeeeeeeeeeeeeeeeeeee"
	rehomePolicyID         = "ffffffffffffffffffffffff"
	rehomeStoredUnderIndex = 10000
)

// rehomeController holds zones u-a, u-b and Internal, and the given policies
// from u-a to u-b unless one says otherwise.
func rehomeController(t *testing.T, policies ...map[string]any) *ui.ApiClient {
	t.Helper()
	col := firewallPolicyCollection()
	for i, policy := range policies {
		doc := map[string]any{
			"_id": fmt.Sprintf("u-%d", i), "name": "Block", "action": "BLOCK", "index": rehomeStoredUnderIndex + i,
			"source": map[string]any{"zone_id": "u-a"}, "destination": map[string]any{"zone_id": "u-b"},
		}
		maps.Copy(doc, policy)
		col.docs = append(col.docs, doc)
	}
	c := newWireController(t, col,
		&wireCollection{path: "/v2/api/site/default/firewall/zone", docs: []map[string]any{
			{"_id": "u-a", "name": "a"}, {"_id": "u-b", "name": "b"}, {"_id": "u-internal", "name": "Internal"},
		}},
		&wireCollection{
			path: "/api/s/default/rest/networkconf", v1: true,
			docs:   []map[string]any{{"_id": rehomeNetworkOld}, {"_id": rehomeNetworkOther}},
			answer: func(doc map[string]any) { doc["_id"] = "u-" + doc["_id"].(string) }, //nolint:forcetypeassert // set above
		})
	c.version = "11.1.61"
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: c.url, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func rehomePrior(t *testing.T, source, destination string, change func(*ui.FirewallPolicy)) *firewallPolicyKitModel {
	t.Helper()
	stored := &ui.FirewallPolicy{
		ID: rehomePolicyID, Name: new("Block"), Action: new("BLOCK"), Index: new(int64(rehomeStoredUnderIndex)),
		Source:      &ui.FirewallPolicySource{ZoneID: new(source)},
		Destination: &ui.FirewallPolicyDestination{ZoneID: new(destination)},
	}
	if change != nil {
		change(stored)
	}
	var model firewallPolicyKitModel
	if diags := firewallPolicyKitSpec().ToModel(context.Background(), stored, &model, "default"); diags.HasError() {
		t.Fatal(diags)
	}
	return &model
}

func TestFirewallPolicyRehome(t *testing.T) {
	between := func(source, destination string, more map[string]any) map[string]any {
		return merged(map[string]any{
			"source": map[string]any{"zone_id": source}, "destination": map[string]any{"zone_id": destination},
		}, more)
	}
	toNetwork := func(id string) map[string]any {
		return between("u-a", "u-b", map[string]any{"source": map[string]any{
			"zone_id": "u-a", "matching_target": "NETWORK", "network_ids": []any{id},
		}})
	}
	tcp := map[string]any{"protocol": "tcp"}
	for name, test := range map[string]struct {
		policies            []map[string]any
		source, destination string
		change              func(*ui.FirewallPolicy)
		want                string
		refused             bool
	}{
		"both zones known":  {[]map[string]any{{}}, rehomeA, rehomeB, nil, "u-0", false},
		"reverse direction": {[]map[string]any{{}, between("u-b", "u-a", nil)}, rehomeB, rehomeA, nil, "u-1", false},
		"a zone known by its recorded name": {
			[]map[string]any{between("u-internal", "u-b", nil)}, rehomeInternal, rehomeB, nil, "u-0", false,
		},
		"namesake of another zone pair, the policy itself gone": {
			[]map[string]any{between("u-a", "u-internal", nil)}, rehomeA, rehomeB, nil, "", false,
		},
		"unknown zone, one candidate": {[]map[string]any{{}}, rehomeA, rehomePolicyID, nil, "", false},
		"namesakes told apart by protocol, indexes exchanged": {
			[]map[string]any{{}, tcp}, rehomeA, rehomeB, func(p *ui.FirewallPolicy) { p.Protocol = new("tcp") }, "u-1", false,
		},
		"namesake with another protocol, the policy itself gone": {
			[]map[string]any{tcp}, rehomeA, rehomeB, nil, "", false,
		},
		"namesakes told apart by network": {
			[]map[string]any{toNetwork("u-" + rehomeNetworkOther), toNetwork("u-" + rehomeNetworkOld)},
			rehomeA, rehomeB,
			func(p *ui.FirewallPolicy) {
				p.Source.MatchingTarget, p.Source.NetworkIDs = new("NETWORK"), []string{rehomeNetworkOld}
			}, "u-1", false,
		},
		"an inverted namesake": {
			[]map[string]any{between("u-a", "u-b", map[string]any{"source": map[string]any{
				"zone_id": "u-a", "match_opposite_ips": true,
			}})}, rehomeA, rehomeB, nil, "", false,
		},
		"only the index tells them apart": {[]map[string]any{{}, {}}, rehomeA, rehomeB, nil, "", true},
		"moved by an order":               {[]map[string]any{{"index": 10007}}, rehomeA, rehomeB, nil, "u-0", false},
		"a predefined policy never fits":  {[]map[string]any{{"predefined": true}}, rehomeA, rehomeB, nil, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			moved := &sync.Map{}
			moved.Store(rehomeA, "u-a")
			moved.Store(rehomeB, "u-b")
			ctx := context.WithValue(context.Background(), policyZoneNames{}, map[string]string{rehomeInternal: "Internal"})
			found, err := firewallPolicyRehome(rehomeController(t, test.policies...), moved, &sync.Map{})(
				ctx, "default", rehomePrior(t, test.source, test.destination, test.change))
			if (err != nil) != test.refused {
				t.Fatalf("error = %v, want refused = %v", err, test.refused)
			}
			got := ""
			if found != nil {
				got = found.ID
			}
			if got != test.want {
				t.Errorf("found %q, want %q", got, test.want)
			}
		})
	}
}

// Of two managed namesakes one was deleted. Both match the other, so the
// refresh has to stop whichever comes first.
func TestFirewallPolicyRehomeRefusesASecondClaim(t *testing.T) {
	moved, policies := &sync.Map{}, &sync.Map{}
	moved.Store(rehomeA, "u-a")
	moved.Store(rehomeB, "u-b")
	rehome := firewallPolicyRehome(rehomeController(t, map[string]any{}), moved, policies)
	first, second := rehomePrior(t, rehomeA, rehomeB, nil), rehomePrior(t, rehomeA, rehomeB, nil)
	second.ID = types.StringValue(rehomeNetworkOther)
	if found, err := rehome(context.Background(), "default", first); err != nil || found == nil {
		t.Fatalf("got %v, %v; want the policy", found, err)
	}
	if found, err := rehome(context.Background(), "default", second); err == nil {
		t.Errorf("the second policy moved to %s as well", found.ID)
	}
}
