package unifi

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func vpnClientCollections() []*wireCollection {
	return []*wireCollection{networkCollection(), {path: "/api/s/branch/rest/networkconf", v1: true}}
}

func vpnClientPeer(extra map[string]any) map[string]any {
	return merged(map[string]any{"ip": "10.99.0.1", "port": 51820, "public_key": "peer-public-key"}, extra)
}

func vpnClientWith(wireguard map[string]any) map[string]any {
	return map[string]any{
		"name": "tunnel", "subnet": "10.50.0.2/24",
		"wireguard": merged(map[string]any{"private_key": "client-private-key"}, wireguard),
	}
}

// vpnClientManual is a tunnel to one peer, with the key in the plain attribute.
func vpnClientManual(wireguard map[string]any) map[string]any {
	return vpnClientWith(merged(map[string]any{"peer": vpnClientPeer(nil)}, wireguard))
}

func vpnClientFileContent(lines string) string {
	return base64.StdEncoding.EncodeToString(
		[]byte("[Interface]\nPrivateKey = file-private-key\nAddress = 10.50.0.2/24\n" + lines))
}

// vpnClientFile is a tunnel described by a WireGuard configuration file.
func vpnClientFile(lines string, wireguard map[string]any) map[string]any {
	return vpnClientWith(merged(map[string]any{"configuration": map[string]any{
		"filename": "wg0.conf", "content": vpnClientFileContent(lines),
	}}, wireguard))
}

const (
	vpnClientFilePeer = "[Peer]\nPublicKey = file-peer-key\nEndpoint = 10.99.0.2:51821\nAllowedIPs = 0.0.0.0/0\n"
	vpnClientFilePSK  = "PresharedKey = file-preshared-key\n"
)

func vpnClientManualSteps() []wireStep {
	return []wireStep{
		{"create with a peer", vpnClientManual(nil)},
		{"change the name", merged(vpnClientManual(nil), map[string]any{"name": "tunnel-2"})},
		{"set every attribute", merged(vpnClientManual(map[string]any{
			"interface": "wan2", "dns_servers": []any{"10.0.0.53", "10.0.0.54"},
			"preshared_key_enabled": true, "preshared_key": "shared-key",
			"peer": vpnClientPeer(map[string]any{"port": 51999}),
		}), map[string]any{"enabled": true, "default_route": true, "pull_dns": true, "subnet": "10.50.1.2/24"})},
		{"one DNS server", vpnClientManual(map[string]any{
			"interface": "wan", "dns_servers": []any{"10.0.0.53"}, "preshared_key_enabled": true, "preshared_key": "shared-key",
		})},
		{"no DNS server", vpnClientManual(map[string]any{"preshared_key_enabled": true, "preshared_key": "shared-key"})},
		{"every false", merged(vpnClientManual(map[string]any{
			"preshared_key_enabled": false, "preshared_key": "shared-key",
		}), map[string]any{"enabled": false, "default_route": false, "pull_dns": false})},
		{"rotate the private key", vpnClientManual(map[string]any{"private_key": "client-private-key-2"})},
	}
}

func vpnClientFileSteps() []wireStep {
	return []wireStep{
		{"create from a file with DNS and a preshared key", vpnClientFile(
			"DNS = 10.0.0.53, 10.0.0.54\n"+vpnClientFilePeer+vpnClientFilePSK, nil)},
		{"change the name", merged(vpnClientFile(
			"DNS = 10.0.0.53, 10.0.0.54\n"+vpnClientFilePeer+vpnClientFilePSK, nil), map[string]any{"name": "tunnel-2"})},
		{"a file with one DNS server", vpnClientFile("DNS = 10.0.0.53\n"+vpnClientFilePeer+vpnClientFilePSK, nil)},
		{"the block's DNS over the file's", vpnClientFile("DNS = 10.0.0.53\n"+vpnClientFilePeer+vpnClientFilePSK, map[string]any{
			"dns_servers": []any{"10.0.0.63", "10.0.0.64"},
		})},
		{"a file without DNS", vpnClientFile(vpnClientFilePeer+vpnClientFilePSK, nil)},
		{"a stated preshared key beside the file", vpnClientFile(vpnClientFilePeer, map[string]any{
			"preshared_key_enabled": true, "preshared_key": "shared-key",
		})},
		{"swap the file for a peer", vpnClientManual(nil)},
		{"swap the peer for a file", vpnClientFile(vpnClientFilePeer+vpnClientFilePSK, nil)},
	}
}

func vpnClientWriteOnlySteps() []wireStep {
	wo := func(key string, version int, base map[string]any, wireguard map[string]any) map[string]any {
		block := merged(wireBlock(base, "wireguard"), wireguard)
		block = merged(block, map[string]any{"private_key": nil, "private_key_wo": key, "private_key_wo_version": version})
		return merged(base, map[string]any{"wireguard": block})
	}
	return []wireStep{
		{"create", wo("write-only-key", 1, vpnClientManual(nil), nil)},
		{"change another attribute", wo("write-only-key", 1, vpnClientManual(nil), map[string]any{"interface": "wan2"})},
		{"rotate", wo("write-only-key-2", 2, vpnClientManual(nil), map[string]any{"interface": "wan2"})},
		{"over a file's own key", wo("write-only-key-2", 2, vpnClientFile(vpnClientFilePeer+vpnClientFilePSK, nil), nil)},
		{"back to the plain attribute", vpnClientManual(nil)},
	}
}

const (
	vpnClientKeepsRemoved   = "the controller refuses to clear the last DNS server or the peer, so removing one leaves it there"
	vpnClientPeerBesideFile = "peer beside configuration passes validation and is then ignored"
	vpnClientRefusesEmpty   = "the controller refuses it empty"
)

func vpnClientScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"vpn_client": {vpnClientManualSteps(), map[string]string{
			"no DNS server": vpnClientKeepsRemoved, "every false": vpnClientKeepsRemoved,
			"rotate the private key": vpnClientKeepsRemoved,
		}},
		"vpn_client_file": {vpnClientFileSteps(), map[string]string{
			"swap the file for a peer": vpnClientKeepsRemoved,
		}},
		"vpn_client_write_only": {steps: vpnClientWriteOnlySteps()},
		"vpn_client_file_without_psk": {steps: []wireStep{
			{"create from a file with neither DNS nor a preshared key", vpnClientFile(vpnClientFilePeer, nil)},
		}},
		"vpn_client_site": {steps: []wireStep{
			{"create in another site", merged(vpnClientManual(nil), map[string]any{"site": "branch"})},
			{"change one attribute", merged(vpnClientManual(nil), map[string]any{"site": "branch", "name": "tunnel-2"})},
		}},
	}
}

func TestVPNClientWire(t *testing.T) {
	runWireScenarios(t, "unifi_vpn_client", vpnClientCollections, vpnClientScenarios())
}

func TestVPNClientWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_vpn_client", map[string]string{
		`wireguard.configuration.content=""`:  "a file without a peer is refused when it is applied",
		`wireguard.configuration.filename=""`: "never sent; the traps cover it",
		`wireguard.peer.ip=""`:                vpnClientRefusesEmpty, `wireguard.peer.public_key=""`: vpnClientRefusesEmpty,
		`wireguard.preshared_key=""`: vpnClientRefusesEmpty, `wireguard.private_key=""`: vpnClientRefusesEmpty,
		`wireguard.private_key_wo=""`: "an empty write-only key counts as none, so nothing is written",
		`site=""`:                     "an empty site is the provider's own site, as if unset",
	}, vpnClientScenarios())
}

func vpnClientFixture(config map[string]any) wireFixture {
	return wireFixture{"unifi_vpn_client", vpnClientCollections, config}
}

func TestVPNClientTraps(t *testing.T) {
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	runWireTraps(t, "unifi_vpn_client", vpnClientCollections, map[string]wireTrap{
		"preshared key removed": {"", pair(
			vpnClientManual(map[string]any{"preshared_key_enabled": true, "preshared_key": "shared-key"}), vpnClientManual(nil))},
		"DNS servers removed": {vpnClientKeepsRemoved, pair(vpnClientManual(map[string]any{"dns_servers": []any{"10.0.0.53"}}), vpnClientManual(nil))},
		"file without a preshared key updated": {"", pair(
			vpnClientFile(vpnClientFilePeer, nil), merged(vpnClientFile(vpnClientFilePeer, nil), map[string]any{"name": "tunnel-2"}))},
		"preshared key emptied": {"", pair(
			vpnClientManual(map[string]any{"preshared_key_enabled": true, "preshared_key": "shared-key"}),
			vpnClientManual(map[string]any{"preshared_key_enabled": true, "preshared_key": ""}))},
		"private key emptied": {"", pair(vpnClientManual(nil), vpnClientManual(map[string]any{"private_key": ""}))},
		"peer address emptied": {"", pair(vpnClientManual(nil),
			vpnClientManual(map[string]any{"peer": vpnClientPeer(map[string]any{"ip": ""})}))},
		"peer key emptied": {"", pair(vpnClientManual(nil),
			vpnClientManual(map[string]any{"peer": vpnClientPeer(map[string]any{"public_key": ""})}))},
		"file name emptied": {"", pair(vpnClientManual(nil), vpnClientWith(map[string]any{"configuration": map[string]any{
			"filename": "", "content": vpnClientFileContent(vpnClientFilePeer + vpnClientFilePSK),
		}}))},
		"file swapped for a peer": {"", pair(
			vpnClientFile(vpnClientFilePeer+vpnClientFilePSK, nil), vpnClientManual(nil))},
		"peer and file together": {vpnClientPeerBesideFile, pair(vpnClientManual(nil),
			vpnClientFile(vpnClientFilePeer+vpnClientFilePSK, map[string]any{"peer": vpnClientPeer(nil)}))},
	})
}

func TestVPNClientImportThenEmptyPlan(t *testing.T) {
	vpnClientFixture(vpnClientManual(map[string]any{
		"dns_servers": []any{"10.0.0.53"}, "preshared_key_enabled": true, "preshared_key": "shared-key",
	})).requireImport(t, networkID)
}

func TestVPNClientUnmodelledKeySurvives(t *testing.T) {
	vpnClientFixture(vpnClientManual(nil)).requireUnmodelledKeySurvives(t, map[string]any{"name": "tunnel-2"})
}

func TestVPNClientDriftIsSeen(t *testing.T) {
	tunnel := vpnClientFixture(vpnClientManual(map[string]any{
		"dns_servers": []any{"10.0.0.53"}, "preshared_key_enabled": true, "preshared_key": "shared-key", "interface": "wan",
	}))
	tunnel.config["default_route"] = false
	for attribute, change := range map[string]map[string]any{
		"default_route": {"vpn_client_default_route": true}, "port": {"wireguard_client_peer_port": 1},
		"dns_servers": {"dhcpd_dns_1": "10.0.0.99"}, "private_key": {"x_wireguard_private_key": "changed"},
		"preshared_key": {"wireguard_client_preshared_key": "changed"}, "interface": {"wireguard_interface": "wan3"},
	} {
		tunnel.requireDriftSeen(t, attribute, change)
	}
}

func TestVPNClientDroppedValueIsSeen(t *testing.T) {
	vpnClientFixture(merged(vpnClientManual(nil), map[string]any{"pull_dns": true})).
		requireDroppedValueSeen(t, "pull_dns", "vpn_client_pull_dns")
}

// A view-only login is not shown the secrets; state keeps them. An empty
// secret is one somebody removed, and the plan puts it back.
func TestVPNClientWithheldSecrets(t *testing.T) {
	config := vpnClientManual(map[string]any{"preshared_key_enabled": true, "preshared_key": "shared-key"})
	col, _, r := vpnClientFixture(config).apply(t)
	keys := []string{"x_wireguard_private_key", "wireguard_client_preshared_key"}
	col.answer = func(doc map[string]any) {
		for _, key := range keys {
			delete(doc, key)
		}
	}
	r.requireNoChanges(t, config)
	col.answer = func(doc map[string]any) {
		for _, key := range keys {
			doc[key] = ""
		}
	}
	requireChangeOf(t, r.changes(t, config), "private_key")
}

// A write-only key never reaches state, whatever the controller echoes.
func TestVPNClientWriteOnlyKeyStaysOut(t *testing.T) {
	_, _, r := vpnClientFixture(vpnClientWriteOnlySteps()[0].config).apply(t)
	r.refresh(t)
	if state := r.attr(t, "wireguard").String(); strings.Contains(state, "write-only-key") {
		t.Error("the write-only key is in state")
	}
}

func TestVPNClientNeedsAPeerOrAFile(t *testing.T) {
	r := newWireResource(t, newWireController(t).url, "unifi_vpn_client")
	config := vpnClientManual(map[string]any{"peer": nil})
	if errors := validationErrors(t, r, config); len(errors) == 0 {
		t.Error("a tunnel with neither a peer nor a configuration file is accepted")
	}
}

// validationErrors is each error's attribute path, "" for one without.
func validationErrors(t *testing.T, r *wireResource, config map[string]any) []string {
	t.Helper()
	resp, err := r.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: r.typeName, Config: dynamicValue(t, r.typ, r.config(t, config)),
		ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true},
	})
	if err != nil {
		t.Fatalf("ValidateResourceConfig: %v", err)
	}
	var out []string
	for _, d := range resp.Diagnostics {
		if d.Severity != tfprotov6.DiagnosticSeverityError {
			continue
		}
		var names []string
		for _, step := range d.Attribute.Steps() {
			if name, ok := step.(tftypes.AttributeName); ok {
				names = append(names, string(name))
			}
		}
		out = append(out, strings.Join(names, "."))
	}
	return out
}
