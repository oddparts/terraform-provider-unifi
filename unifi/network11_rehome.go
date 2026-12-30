package unifi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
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

// firewallPolicyRehome matches by name, action, zones and firewallPolicyTraits,
// not by index, which an order changes. firewallPolicyOrderRehome uses the move.
func firewallPolicyRehome(
	client *ui.ApiClient,
	moved, movedPolicies *sync.Map,
) func(context.Context, string, *firewallPolicyKitModel) (*ui.FirewallPolicy, error) {
	return func(ctx context.Context, site string, prior *firewallPolicyKitModel) (*ui.FirewallPolicy, error) {
		name := prior.Name.ValueString()
		if name == "" {
			return nil, nil
		}
		source, err := firewallZoneFollow(ctx, client, site, moved, objectZoneID(prior.Source))
		if err != nil || source == "" {
			return nil, err
		}
		destination, err := firewallZoneFollow(ctx, client, site, moved, objectZoneID(prior.Destination))
		if err != nil || destination == "" {
			return nil, err
		}
		wanted, err := firewallPolicyTraits(ctx, client, site, prior)
		if err != nil {
			return nil, err
		}
		policies, err := client.ListFirewallPolicy(ctx, site)
		if err != nil {
			return nil, err
		}
		var candidates []ui.FirewallPolicy
		for i := range policies {
			p := &policies[i]
			from, to := firewallPolicyZones(p)
			if util.OrZero(p.Name) != name || util.OrZero(p.Predefined) ||
				util.OrZero(p.Action) != prior.Action.ValueString() || from != source || to != destination {
				continue
			}
			var model firewallPolicyKitModel
			if diags := firewallPolicyKitSpec().ToModel(ctx, p, &model, site); diags.HasError() {
				return nil, fmt.Errorf("read firewall policy %s: %s", p.ID, diags.Errors()[0].Detail())
			}
			traits, err := firewallPolicyTraits(ctx, client, site, &model)
			if err != nil {
				return nil, err
			}
			if maps.Equal(traits, wanted) {
				candidates = append(candidates, *p)
			}
		}
		found, err := resourcekit.UniqueMatch(candidates, fmt.Sprintf("firewall policy name %q", name),
			func(*ui.FirewallPolicy) bool { return true })
		if found == nil {
			return nil, err
		}
		old := prior.ID.ValueString()
		movedPolicies.Store(old, movedPolicy{id: found.ID, source: source, destination: destination})
		// Stored before looking, so of two refreshes at once one sees the other.
		movedPolicies.Range(func(other, to any) bool {
			//nolint:forcetypeassert // only this function stores here
			if other != old && to.(movedPolicy).id == found.ID {
				err = fmt.Errorf("the state has two policies, %s and %s, that both match %s, so the provider "+
					"cannot tell which one it was; re-import them by their new ids", old, other, found.ID)
			}
			return err == nil
		})
		if err != nil {
			return nil, err
		}
		return found, nil
	}
}

// firewallZoneFollow is the new id of a zone, or "" when nothing says which
// zone it was: neither its own refresh nor the name recorded before the upgrade.
func firewallZoneFollow(
	ctx context.Context, client *ui.ApiClient, site string, moved *sync.Map, old string,
) (string, error) {
	if !legacyID.MatchString(old) {
		return old, nil
	}
	if current, ok := moved.Load(old); ok {
		return current.(string), nil //nolint:forcetypeassert // only firewallZoneRehome stores here
	}
	names, _ := ctx.Value(policyZoneNames{}).(map[string]string)
	name := names[old]
	if name == "" {
		return "", nil
	}
	zones, err := client.ListFirewallZone(ctx, site)
	if err != nil {
		return "", err
	}
	zone, err := resourcekit.UniqueMatch(zones, fmt.Sprintf("zone name %q", name),
		func(z *ui.FirewallZone) bool { return util.OrZero(z.Name) == name })
	if zone == nil {
		return "", err
	}
	return zone.ID, nil
}

// firewallPolicyTraits is what tells a policy from its namesakes. Network 11
// maps old network ids. It maps no other reference, so only presence counts.
func firewallPolicyTraits(
	ctx context.Context, client *ui.ApiClient, site string, policy *firewallPolicyKitModel,
) (map[string]string, error) {
	traits := map[string]string{}
	add := func(name string, value attr.Value) {
		if value == nil || value.IsNull() || value.IsUnknown() || resourcekit.IsZero(ctx, value) {
			return
		}
		traits[name] = value.String()
		if list, ok := value.(types.List); ok {
			members := listedPolicies(list)
			slices.Sort(members)
			traits[name] = strings.Join(members, "\n")
		}
	}
	add("description", policy.Description)
	add("protocol", policy.Protocol)
	add("ip_version", policy.IPVersion)
	for side, endpoint := range map[string]types.Object{"source": policy.Source, "destination": policy.Destination} {
		held := endpoint.Attributes()
		for _, name := range []string{
			"matching_target", "ips", "port", "client_macs", "macs", "regions", "web_domains",
			"match_mac", "match_opposite_ips", "match_opposite_networks", "match_opposite_ports",
		} {
			add(side+"."+name, held[name])
		}
		for _, name := range []string{"ip_group_id", "port_group_id", "mac_group_id", "web_group_id"} {
			if id, ok := held[name].(types.String); ok && id.ValueString() != "" {
				traits[side+"."+name] = "set"
			}
		}
		networks, _ := held["network_ids"].(types.List)
		var current []attr.Value
		for _, id := range listedPolicies(networks) {
			if legacyID.MatchString(id) {
				network, err := client.GetNetwork(ctx, site, id)
				var notFound *ui.NotFoundError
				if err != nil && !errors.As(err, &notFound) {
					return nil, err
				}
				if err == nil {
					id = network.ID
				}
			}
			current = append(current, types.StringValue(id))
		}
		add(side+".network_ids", types.ListValueMust(types.StringType, current))
	}
	return traits, nil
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
