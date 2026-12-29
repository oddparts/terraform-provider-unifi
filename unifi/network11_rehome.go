package unifi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// The re-home keys below are the ones go-unifi's docs/network11-rekeying.md
// measured unique on an upgraded 11.0.104 controller, for collections whose
// old id answers 404 and that keep no legacy_id.

// firewallZoneRehome matches by name: unique on the measured site, and
// unchanged by the upgrade. It records the move for firewallPolicyRehome.
func firewallZoneRehome(
	client *ui.ApiClient,
	moved *sync.Map,
) func(context.Context, string, *firewallZoneKitModel) (*ui.FirewallZone, error) {
	return func(ctx context.Context, site string, prior *firewallZoneKitModel) (*ui.FirewallZone, error) {
		name := prior.Name.ValueString()
		if name == "" {
			return nil, nil
		}
		zones, err := client.ListFirewallZone(ctx, site)
		if err != nil {
			return nil, err
		}
		zone, err := resourcekit.UniqueMatch(zones, fmt.Sprintf("zone name %q", name),
			func(z *ui.FirewallZone) bool { return util.OrZero(z.Name) == name })
		if zone != nil {
			moved.Store(prior.ID.ValueString(), zone.ID)
		}
		return zone, err
	}
}

// firewallPolicyRehome matches by name, action, index and zones. Names repeat,
// and an index is only unique within a zone pair. State has the old zone ids,
// which nothing on the controller maps, so zones are compared through the ones
// moved in this run: a policy that references a unifi_firewall_zone refreshes
// after it. The index in state is out of date after a unifi_firewall_policy_order
// moved the policy in the last apply, so between two known zones the name and
// action also do alone. It records the move for firewallPolicyOrderRehome.
func firewallPolicyRehome(
	client *ui.ApiClient,
	moved, movedPolicies *sync.Map,
) func(context.Context, string, *firewallPolicyKitModel) (*ui.FirewallPolicy, error) {
	return func(ctx context.Context, site string, prior *firewallPolicyKitModel) (*ui.FirewallPolicy, error) {
		name := prior.Name.ValueString()
		if name == "" || prior.Index.IsNull() {
			return nil, nil
		}
		source, destination := objectZoneID(prior.Source), objectZoneID(prior.Destination)
		isZone := func(old, id string) bool {
			current, known := moved.Load(old)
			return !known || current == id
		}
		policies, err := client.ListFirewallPolicy(ctx, site)
		if err != nil {
			return nil, err
		}
		_, fromKnown := moved.Load(source)
		_, toKnown := moved.Load(destination)
		match := func(key string, anyIndex bool) (*ui.FirewallPolicy, error) {
			return resourcekit.UniqueMatch(policies, key, func(p *ui.FirewallPolicy) bool {
				if p.Source == nil || p.Destination == nil {
					return false
				}
				from, to := firewallPolicyZones(p)
				return util.OrZero(p.Name) == name && !util.OrZero(p.Predefined) &&
					util.OrZero(p.Action) == prior.Action.ValueString() &&
					(anyIndex || p.Index != nil && *p.Index == prior.Index.ValueInt64()) &&
					(from == to) == (source == destination) && isZone(source, from) && isZone(destination, to)
			})
		}
		found, err := match(fmt.Sprintf("firewall policy name %q at index %d", name, prior.Index.ValueInt64()), false)
		if found == nil && err == nil && fromKnown && toKnown {
			found, err = match(fmt.Sprintf("firewall policy name %q", name), true)
		}
		if found != nil {
			from, to := firewallPolicyZones(found)
			movedPolicies.Store(prior.ID.ValueString(), movedPolicy{id: found.ID, source: from, destination: to})
		}
		return found, err
	}
}

// movedPolicy is where Network 11 took a firewall policy.
type movedPolicy struct{ id, source, destination string }

func objectZoneID(endpoint types.Object) string {
	id, _ := endpoint.Attributes()["zone_id"].(types.String)
	return id.ValueString()
}

// dnsRecordRehome matches by key and record type together: an A and an AAAA
// record share a key.
func dnsRecordRehome(
	client *ui.ApiClient,
) func(context.Context, string, *dnsRecordKitModel) (*ui.DNSRecord, error) {
	return func(ctx context.Context, site string, prior *dnsRecordKitModel) (*ui.DNSRecord, error) {
		key, recordType := prior.Name.ValueString(), prior.RecordType.ValueString()
		if key == "" || recordType == "" {
			return nil, nil
		}
		records, err := client.ListDNSRecord(ctx, site)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(records, fmt.Sprintf("DNS record %s %q", recordType, key),
			func(r *ui.DNSRecord) bool {
				return util.OrZero(r.Key) == key && util.OrZero(r.RecordType) == recordType
			})
	}
}

// powerSupervisorRehome matches by the supervised client's MAC; a
// supervisor has no name.
func powerSupervisorRehome(
	client *ui.ApiClient,
) func(context.Context, string, *powerSupervisorKitModel) (*ui.PowerSupervisor, error) {
	return func(ctx context.Context, site string, prior *powerSupervisorKitModel) (*ui.PowerSupervisor, error) {
		mac := strings.ToLower(prior.DeviceMAC.ValueString())
		if mac == "" {
			return nil, nil
		}
		supervisors, err := client.ListPowerSupervisors(ctx, site)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(supervisors, fmt.Sprintf("power supervisor MAC %s", mac),
			func(s *ui.PowerSupervisor) bool { return strings.ToLower(util.OrZero(s.ClientMAC)) == mac })
	}
}

// apGroupRehome matches by name. UniqueMatch refuses a shared name, so a
// weak key can only stop the refresh, never point state at the wrong group.
func apGroupRehome(
	client *ui.ApiClient,
) func(context.Context, string, *apGroupKitModel) (*ui.APGroup, error) {
	return func(ctx context.Context, site string, prior *apGroupKitModel) (*ui.APGroup, error) {
		name := prior.Name.ValueString()
		if name == "" {
			return nil, nil
		}
		groups, err := client.ListAPGroup(ctx, site)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(groups, fmt.Sprintf("AP group name %q", name),
			func(g *ui.APGroup) bool { return util.OrZero(g.Name) == name })
	}
}

// siteRehome matches by the site's short name ("default"), which the upgrade
// leaves alone and the controller keeps unique. Sites are controller-wide, so
// the kit's site argument does not apply.
func siteRehome(
	client *ui.ApiClient,
) func(context.Context, string, *siteKitModel) (*ui.Site, error) {
	return func(ctx context.Context, _ string, prior *siteKitModel) (*ui.Site, error) {
		name := prior.Name.ValueString()
		if name == "" {
			return nil, nil
		}
		sites, err := client.ListSites(ctx)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(sites, fmt.Sprintf("site name %q", name),
			func(s *ui.Site) bool { return util.OrZero(s.Name) == name })
	}
}

// wireguardPeerRehome finds a peer Network 11 re-keyed. The migration gives
// both the peer and its server network new ids, and the peer's old id stops
// resolving. The server network still answers a GET by its old id, under its
// new one, so the peer's parent is found first. Within that server the
// peer's public key is unique (WireGuard identifies a peer by it); the name
// is the fallback only when no key is stored.
func wireguardPeerRehome(
	client *ui.ApiClient,
) func(context.Context, string, *wireguardPeerKitModel) (*ui.WireGuardPeer, error) {
	return func(ctx context.Context, site string, prior *wireguardPeerKitModel) (*ui.WireGuardPeer, error) {
		storedNetwork := prior.NetworkID.ValueString()
		if storedNetwork == "" {
			return nil, nil
		}
		server, err := client.GetNetwork(ctx, site, storedNetwork)
		var notFound *ui.NotFoundError
		if errors.As(err, &notFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		peers, err := client.ListWireGuardPeers(ctx, site, server.ID)
		if err != nil {
			return nil, err
		}
		key, name := prior.PublicKey.ValueString(), prior.Name.ValueString()
		var found *ui.WireGuardPeer
		switch {
		case key != "":
			found, err = resourcekit.UniqueMatch(peers, fmt.Sprintf("WireGuard public key %s", key),
				func(p *ui.WireGuardPeer) bool { return util.OrZero(p.PublicKey) == key })
		case name != "":
			found, err = resourcekit.UniqueMatch(peers, fmt.Sprintf("WireGuard peer name %q", name),
				func(p *ui.WireGuardPeer) bool { return util.OrZero(p.Name) == name })
		}
		if found != nil && util.OrZero(found.NetworkID) == "" {
			// The peer list is scoped by its URL and may not repeat the parent.
			found.NetworkID = new(server.ID)
		}
		return found, err
	}
}
