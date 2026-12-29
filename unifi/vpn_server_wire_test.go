package unifi

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

// vpnServerIssue is the certificate material a controller issues for an
// OpenVPN server that was created without any.
func vpnServerIssue(body map[string]any) {
	if body["vpn_type"] != "openvpn-server" {
		return
	}
	for _, key := range []string{
		"x_server_crt", "x_server_key", "x_dh_key", "x_shared_client_key", "x_shared_client_crt", "x_auth_key", "x_ca_crt", "x_ca_key",
	} {
		if body[key] == nil {
			body[key] = "issued-" + key
		}
	}
}

func vpnServerCollections() []*wireCollection {
	return []*wireCollection{
		{path: "/api/s/default/rest/networkconf", v1: true, store: vpnServerIssue},
		{path: "/api/s/branch/rest/networkconf", v1: true},
	}
}

func vpnServerWith(kind string, block, extra map[string]any) map[string]any {
	return merged(map[string]any{"name": "road", "subnet": "10.60.0.1/24", kind: block}, extra)
}

func vpnServerWireguard(extra map[string]any) map[string]any {
	key := base64.StdEncoding.EncodeToString([]byte("an example key of 32 bytes.....!"))
	return vpnServerWith("wireguard", map[string]any{"private_key": key}, extra)
}

func vpnServerL2TP(extra map[string]any) map[string]any {
	return vpnServerWith("l2tp", map[string]any{"pre_shared_key": "shared-key"}, extra)
}

func vpnServerOpenVPN(extra map[string]any) map[string]any {
	return vpnServerWith("openvpn", map[string]any{}, extra)
}

func vpnServerWAN(ip, iface string) map[string]any {
	return map[string]any{"wan": map[string]any{"ip": ip, "interface": iface}}
}

func vpnServerDNS(enabled any, servers ...any) map[string]any {
	return map[string]any{"dns": map[string]any{"enabled": enabled, "servers": servers}}
}

func vpnServerWireguardSteps() []wireStep {
	key := base64.StdEncoding.EncodeToString([]byte("another example of 32 bytes....!"))
	return []wireStep{
		{"create", vpnServerWireguard(nil)},
		{"change the name", vpnServerWireguard(map[string]any{"name": "road-2"})},
		{"set every attribute", vpnServerWireguard(merged(map[string]any{
			"enabled": true, "subnet": "10.61.0.1/24", "radiusprofile_id": "0000000000000000000000aa",
			"wireguard": map[string]any{"private_key": key, "port": 51999},
			"dns":       map[string]any{"enabled": true, "servers": []any{"10.0.0.53", "10.0.0.54", "10.0.0.55", "10.0.0.56"}},
		}, vpnServerWAN("198.51.100.4", "wan2")))},
		{"disable", vpnServerWireguard(map[string]any{"enabled": false, "radiusprofile_id": "0000000000000000000000aa"})},
	}
}

func vpnServerDNSSteps() []wireStep {
	return []wireStep{
		{"create with one server", vpnServerWireguard(vpnServerDNS(nil, "10.0.0.53"))},
		{"grow to four", vpnServerWireguard(vpnServerDNS(nil, "10.0.0.53", "10.0.0.54", "10.0.0.55", "10.0.0.56"))},
		{"shrink to two", vpnServerWireguard(vpnServerDNS(nil, "10.0.0.63", "10.0.0.54"))},
		{"DNS off, servers kept", vpnServerWireguard(vpnServerDNS(false, "10.0.0.63", "10.0.0.54"))},
		{"DNS on without naming the servers", vpnServerWireguard(map[string]any{"dns": map[string]any{"enabled": true}})},
		{"no server", vpnServerWireguard(vpnServerDNS(false))},
		{"block removed", vpnServerWireguard(map[string]any{"name": "road-2"})},
	}
}

func vpnServerL2TPSteps() []wireStep {
	block := func(weak any, key string) map[string]any {
		return map[string]any{"l2tp": map[string]any{"allow_weak_ciphers": weak, "pre_shared_key": key}}
	}
	return []wireStep{
		{"create", vpnServerL2TP(nil)},
		{"change the name", vpnServerL2TP(map[string]any{"name": "road-2"})},
		{"allow weak ciphers on another WAN", vpnServerL2TP(merged(block(true, "shared-key-2"), vpnServerWAN("198.51.100.4", "wan2")))},
		{"refuse weak ciphers", vpnServerL2TP(merged(block(false, "shared-key-2"), vpnServerWAN("any", "wan")))},
		{"DNS and RADIUS", vpnServerL2TP(merged(vpnServerDNS(true, "10.0.0.53"), map[string]any{
			"radiusprofile_id": "0000000000000000000000aa",
		}))},
	}
}

func vpnServerOpenVPNSteps() []wireStep {
	block := func(port int, mode, cipher string) map[string]any {
		return map[string]any{"openvpn": map[string]any{"port": port, "mode": mode, "encryption_cipher": cipher}}
	}
	return []wireStep{
		{"create", vpnServerOpenVPN(nil)},
		{"change the name", vpnServerOpenVPN(map[string]any{"name": "road-2"})},
		{"set every member on another WAN", vpnServerOpenVPN(merged(block(1195, "server", "AES_128_CBC"), vpnServerWAN("198.51.100.4", "wan2")))},
		{"site to site", vpnServerOpenVPN(block(1195, "site-to-site", "AES_192_CBC"))},
		{"client", vpnServerOpenVPN(block(1195, "client", "BF_CBC"))},
		{"DNS and RADIUS", vpnServerOpenVPN(merged(vpnServerDNS(true, "10.0.0.53"), map[string]any{
			"radiusprofile_id": "0000000000000000000000aa",
		}))},
	}
}

const (
	vpnServerKeepsType    = "the type in state wins over the one that replaces it"
	vpnServerKeepsRemoved = "removing an optional attribute leaves its value on the controller"
	vpnServerTwoTypes     = "two types pass validation and only the first is used"
	vpnServerEmptyString  = "an empty string fails the update or reads back as null"
)

func vpnServerScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"vpn_server":         {vpnServerWireguardSteps(), nil},
		"vpn_server_dns":     {vpnServerDNSSteps(), map[string]string{"DNS on without naming the servers": vpnServerKeepsRemoved}},
		"vpn_server_l2tp":    {steps: vpnServerL2TPSteps()},
		"vpn_server_openvpn": {steps: vpnServerOpenVPNSteps()},
		"vpn_server_type": {[]wireStep{
			{"create as OpenVPN", vpnServerOpenVPN(nil)},
			{"to WireGuard", vpnServerWireguard(nil)},
			{"to L2TP", vpnServerL2TP(nil)},
			{"to OpenVPN", vpnServerOpenVPN(nil)},
		}, map[string]string{"to L2TP": vpnServerKeepsType, "to OpenVPN": vpnServerKeepsType}},
		"vpn_server_type_l2tp": {[]wireStep{
			{"create as L2TP", vpnServerL2TP(nil)},
			{"to OpenVPN", vpnServerOpenVPN(nil)},
			{"to WireGuard", vpnServerWireguard(nil)},
		}, map[string]string{"to OpenVPN": vpnServerKeepsType}},
		"vpn_server_empty": {[]wireStep{
			{"create with empty strings", vpnServerWireguard(merged(vpnServerWAN("", "wan"), map[string]any{"radiusprofile_id": ""}))},
		}, map[string]string{"create with empty strings": vpnServerEmptyString}},
		"vpn_server_create_full": {steps: []wireStep{{"create", vpnServerWireguard(merged(map[string]any{
			"enabled": false, "radiusprofile_id": "0000000000000000000000aa",
			"dns": map[string]any{"enabled": false, "servers": []any{"10.0.0.53", "10.0.0.54"}},
		}, vpnServerWAN("198.51.100.4", "wan2")))}}},
		"vpn_server_site": {steps: []wireStep{
			{"create in another site", vpnServerL2TP(map[string]any{"site": "branch"})},
			{"change one attribute", vpnServerL2TP(map[string]any{"site": "branch", "name": "road-2"})},
		}},
	}
}

func TestVPNServerWire(t *testing.T) {
	runWireScenarios(t, "unifi_vpn_server", vpnServerCollections, vpnServerScenarios())
}

func TestVPNServerWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_vpn_server", map[string]string{
		`wireguard.private_key=""`: "the provider makes a random key instead",
		`site=""`:                  "an empty site is the provider's own site, as if unset",
	}, vpnServerScenarios())
}

func vpnServerFixture(config map[string]any) wireFixture {
	return wireFixture{"unifi_vpn_server", vpnServerCollections, config}
}

// Without a key in the configuration the provider makes one, which no
// recording can hold. All else is sent as if the key had been stated, and
// later updates repeat it.
func TestVPNServerGeneratesAKeyOnce(t *testing.T) {
	stated, generated := vpnServerWireguard(nil), vpnServerWith("wireguard", map[string]any{}, nil)
	_, c, r := vpnServerFixture(stated).apply(t)
	r.apply(t, merged(stated, map[string]any{"name": "road-2"}))
	want := c.takeWrites()[0].Body

	c = newWireController(t, vpnServerCollections()...)
	r = newWireResource(t, c.url, "unifi_vpn_server")
	r.apply(t, generated)
	r.requireNoChanges(t, generated)
	r.apply(t, merged(generated, map[string]any{"name": "road-2"}))
	writes := c.takeWrites()
	key, _ := writes[0].Body["x_wireguard_private_key"].(string)
	if raw, err := base64.StdEncoding.DecodeString(key); err != nil || len(raw) != 32 {
		t.Errorf("the create sent a key of %d bytes, %v", len(raw), err)
	}
	if writes[1].Body["x_wireguard_private_key"] != key {
		t.Error("the update sent another key")
	}
	delete(want, "x_wireguard_private_key")
	delete(writes[1].Body, "x_wireguard_private_key")
	if !reflect.DeepEqual(writes[1].Body, want) {
		t.Errorf("the update sent %v, want %v", writes[1].Body, want)
	}
}

func TestVPNServerTraps(t *testing.T) {
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	runWireTraps(t, "unifi_vpn_server", vpnServerCollections, map[string]wireTrap{
		"wireguard to l2tp":    {vpnServerKeepsType, pair(vpnServerWireguard(nil), vpnServerL2TP(nil))},
		"l2tp to openvpn":      {vpnServerKeepsType, pair(vpnServerL2TP(nil), vpnServerOpenVPN(nil))},
		"openvpn to wireguard": {"", pair(vpnServerOpenVPN(nil), vpnServerWireguard(nil))},
		"two types together": {vpnServerTwoTypes, pair(vpnServerWireguard(nil), vpnServerWireguard(map[string]any{
			"l2tp": map[string]any{"pre_shared_key": "shared-key"},
		}))},
		"RADIUS profile removed":  {vpnServerKeepsRemoved, pair(vpnServerWireguard(map[string]any{"radiusprofile_id": "0000000000000000000000aa"}), vpnServerWireguard(nil))},
		"RADIUS profile emptied":  {vpnServerEmptyString, pair(vpnServerWireguard(map[string]any{"radiusprofile_id": "0000000000000000000000aa"}), vpnServerWireguard(map[string]any{"radiusprofile_id": ""}))},
		"DNS servers removed":     {vpnServerKeepsRemoved, pair(vpnServerWireguard(vpnServerDNS(true, "10.0.0.53")), vpnServerWireguard(map[string]any{"dns": map[string]any{"enabled": true}}))},
		"DNS block removed":       {"", pair(vpnServerWireguard(vpnServerDNS(true, "10.0.0.53")), vpnServerWireguard(nil))},
		"empty DNS block":         {"", pair(vpnServerWireguard(nil), vpnServerWireguard(map[string]any{"dns": map[string]any{}}))},
		"DNS server empty string": {vpnServerEmptyString, pair(vpnServerWireguard(nil), vpnServerWireguard(vpnServerDNS(true, "10.0.0.53", "")))},
		"WAN block removed":       {"", pair(vpnServerWireguard(vpnServerWAN("198.51.100.4", "wan2")), vpnServerWireguard(nil))},
		"WAN address emptied":     {vpnServerEmptyString, pair(vpnServerWireguard(vpnServerWAN("198.51.100.4", "wan2")), vpnServerWireguard(vpnServerWAN("", "wan2")))},
		"private key emptied":     {vpnServerEmptyString, pair(vpnServerWireguard(nil), vpnServerWith("wireguard", map[string]any{"private_key": ""}, nil))},
		"private key removed":     {"", pair(vpnServerWireguard(nil), vpnServerWith("wireguard", map[string]any{}, nil))},
		"port removed":            {"", pair(vpnServerWith("wireguard", map[string]any{"port": 51999}, nil), vpnServerWith("wireguard", map[string]any{}, nil))},
	})
}

func TestVPNServerRefusals(t *testing.T) {
	for _, refusal := range []struct {
		want   string
		config map[string]any
		writes int
	}{
		{"Missing VPN Type Configuration", map[string]any{"name": "road", "subnet": "10.60.0.1/24"}, 0},
		// The key is only parsed to derive the public one, after the create.
		{"Cannot derive the WireGuard public key", vpnServerWith("wireguard", map[string]any{"private_key": "not a key"}, nil), 1},
	} {
		c := newWireController(t, vpnServerCollections()...)
		r := newWireResource(t, c.url, "unifi_vpn_server")
		diags, _ := r.tryApply(t, r.config(t, refusal.config))
		if got := protoErrorText(diags); !strings.Contains(got, refusal.want) {
			t.Errorf("got %q, want %q", got, refusal.want)
		}
		if writes := c.takeWrites(); len(writes) != refusal.writes {
			t.Errorf("%s: sent %v", refusal.want, writes)
		}
	}
}

func TestVPNServerImportThenEmptyPlan(t *testing.T) {
	for kind, config := range map[string]map[string]any{
		"wireguard": vpnServerWireguard(merged(vpnServerDNS(true, "10.0.0.53"), vpnServerWAN("any", "wan2"))),
		"l2tp":      vpnServerL2TP(nil), "openvpn": vpnServerOpenVPN(nil),
	} {
		t.Run(kind, func(t *testing.T) { vpnServerFixture(config).requireImport(t, networkID) })
	}
}

func TestVPNServerUnmodelledKeySurvives(t *testing.T) {
	vpnServerFixture(vpnServerWireguard(nil)).requireUnmodelledKeySurvives(t, map[string]any{"name": "road-2"})
}

func TestVPNServerDriftIsSeen(t *testing.T) {
	stated := merged(merged(vpnServerDNS(true, "10.0.0.53"), vpnServerWAN("any", "wan")), map[string]any{"enabled": true})
	wireguard, l2tp, openvpn := vpnServerWireguard(stated), vpnServerL2TP(stated), vpnServerOpenVPN(stated)
	wireguard["wireguard"].(map[string]any)["port"] = 51820
	l2tp["l2tp"].(map[string]any)["allow_weak_ciphers"] = false
	openvpn["openvpn"].(map[string]any)["encryption_cipher"] = "AES_256_CBC"
	for _, drift := range []struct {
		config    map[string]any
		attribute string
		change    map[string]any
	}{
		{wireguard, "enabled", map[string]any{"enabled": false}},
		{wireguard, "subnet", map[string]any{"ip_subnet": "10.62.0.1/24"}},
		{wireguard, "servers", map[string]any{"dhcpd_dns_2": "10.0.0.99"}},
		{wireguard, "private_key", map[string]any{"x_wireguard_private_key": base64.StdEncoding.EncodeToString(make([]byte, 32))}},
		{wireguard, "port", map[string]any{"local_port": 1}},
		{wireguard, "interface", map[string]any{"wireguard_interface": "wan3"}},
		{l2tp, "allow_weak_ciphers", map[string]any{"l2tp_allow_weak_ciphers": true}},
		{l2tp, "pre_shared_key", map[string]any{"x_ipsec_pre_shared_key": "changed"}},
		{l2tp, "ip", map[string]any{"l2tp_local_wan_ip": "198.51.100.9"}},
		{openvpn, "encryption_cipher", map[string]any{"openvpn_encryption_cipher": "BF_CBC"}},
		{openvpn, "interface", map[string]any{"openvpn_interface": "wan3"}},
	} {
		vpnServerFixture(drift.config).requireDriftSeen(t, drift.attribute, drift.change)
	}
}

func TestVPNServerDroppedValueIsSeen(t *testing.T) {
	vpnServerFixture(vpnServerWireguard(vpnServerDNS(true, "10.0.0.53", "10.0.0.54"))).
		requireDroppedValueSeen(t, "servers", "dhcpd_dns_2")
}

// The controller omits both secrets from what it reports; state keeps them,
// and the WireGuard public key is still derived.
func TestVPNServerWithheldSecrets(t *testing.T) {
	for key, config := range map[string]map[string]any{
		"x_wireguard_private_key": vpnServerWireguard(nil), "x_ipsec_pre_shared_key": vpnServerL2TP(nil),
	} {
		col, c, r := vpnServerFixture(config).apply(t)
		col.answer = func(doc map[string]any) { delete(doc, key) }
		r.requireNoChanges(t, config)
		r.apply(t, merged(config, map[string]any{"name": "road-2"}))
		if writes := c.takeWrites(); writes[0].Body[key] != col.docs[0][key] || writes[0].Body[key] == nil {
			t.Errorf("the update after a withheld %s does not repeat it", key)
		}
	}
}
