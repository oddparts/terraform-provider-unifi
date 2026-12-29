package unifi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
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

func rehomePolicyModel(source, destination string, index int64) *firewallPolicyKitModel {
	zone := func(id string) types.Object {
		return types.ObjectValueMust(
			map[string]attr.Type{"zone_id": types.StringType},
			map[string]attr.Value{"zone_id": types.StringValue(id)})
	}
	return &firewallPolicyKitModel{
		Name: types.StringValue("Block"), Action: types.StringValue("BLOCK"), Index: types.Int64Value(index),
		Source: zone(source), Destination: zone(destination),
	}
}

func TestFirewallPolicyRehomeUsesTheMovedZones(t *testing.T) {
	const a, b = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb"
	policy := func(id, source, destination string, index int, more string) string {
		return fmt.Sprintf(`{"_id":%q,"name":"Block","action":"BLOCK","index":%d,"source":{"zone_id":%q},"destination":{"zone_id":%q}%s}`,
			id, index, source, destination, more)
	}
	api := listServer(t, "/firewall-policies", "["+strings.Join([]string{
		policy("ab", "u-a", "u-b", 10000, ""),
		policy("ba", "u-b", "u-a", 10000, ""),
		policy("ab-second", "u-a", "u-b", 10001, ""),
		policy("aa", "u-a", "u-a", 10002, ""),
		`{"_id":"renumbered","name":"Block SSH","action":"BLOCK","index":10001,"source":{"zone_id":"u-a"},"destination":{"zone_id":"u-b"}}`,
		policy("ab-predefined", "u-a", "u-b", 10003, `,"predefined":true`),
	}, ",")+"]")
	reordered := rehomePolicyModel(a, b, 10007)
	reordered.Name = types.StringValue("Block SSH")
	moved := func(pairs ...string) *sync.Map {
		m := &sync.Map{}
		for i := 0; i < len(pairs); i += 2 {
			m.Store(pairs[i], pairs[i+1])
		}
		return m
	}
	for name, test := range map[string]struct {
		moved   *sync.Map
		prior   *firewallPolicyKitModel
		want    string
		refused bool
	}{
		"both zones known":               {moved(a, "u-a", b, "u-b"), rehomePolicyModel(a, b, 10000), "ab", false},
		"reverse direction":              {moved(a, "u-a", b, "u-b"), rehomePolicyModel(b, a, 10000), "ba", false},
		"one zone known":                 {moved(a, "u-a"), rehomePolicyModel(a, b, 10000), "ab", false},
		"no zone known, unique index":    {moved(), rehomePolicyModel(a, b, 10001), "ab-second", false},
		"no zone known, shared index":    {moved(), rehomePolicyModel(a, b, 10000), "", true},
		"known zones contradict":         {moved(a, "u-c"), rehomePolicyModel(a, b, 10001), "", false},
		"two zones never become one":     {moved(), rehomePolicyModel(a, b, 10002), "", false},
		"a predefined policy never fits": {moved(a, "u-a", b, "u-b"), rehomePolicyModel(a, b, 10003), "", true},
		"reordered, unique name":         {moved(a, "u-a", b, "u-b"), reordered, "renumbered", false},
		"reordered, one zone unknown":    {moved(a, "u-a"), reordered, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			found, err := firewallPolicyRehome(api, test.moved, &sync.Map{})(context.Background(), "default", test.prior)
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
