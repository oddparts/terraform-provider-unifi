package unifi

import (
	"context"
	"fmt"
	"slices"
	"strings"

	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// networkKind is the part of the controller's networkconf collection that one
// resource manages. LANs, WANs and VPNs all live there.
type networkKind struct {
	resource string
	purposes []string
	// vpnTypes narrows the purposes when the resource supports only some.
	vpnTypes []string
}

var (
	lanNetworks = networkKind{
		resource: "unifi_network",
		purposes: []string{ui.PurposeCorporate, ui.PurposeGuest, ui.PurposeVLANOnly},
	}
	wanNetworks       = networkKind{resource: "unifi_wan", purposes: []string{ui.PurposeWAN}}
	vpnClientNetworks = networkKind{
		resource: "unifi_vpn_client",
		purposes: []string{ui.PurposeVPNClient},
		vpnTypes: []string{"wireguard-client"},
	}
	vpnServerNetworks = networkKind{
		resource: "unifi_vpn_server",
		purposes: []string{ui.PurposeUserVPN},
		vpnTypes: []string{"l2tp-server", "openvpn-server", "wireguard-server"},
	}
	siteVPNNetworks = networkKind{
		resource: "unifi_site_to_site_vpn",
		purposes: []string{ui.PurposeSiteVPN},
		vpnTypes: []string{"ipsec-vpn"},
	}
	networkKinds = []networkKind{lanNetworks, wanNetworks, vpnClientNetworks, vpnServerNetworks, siteVPNNetworks}
)

func (k networkKind) has(n *ui.Network) bool {
	vpnType := util.OrZero(n.VPNType)
	return slices.Contains(k.purposes, util.OrZero(n.Purpose)) &&
		(k.vpnTypes == nil || vpnType == "" || slices.Contains(k.vpnTypes, vpnType))
}

// check refuses a network of another kind. One without a purpose passes, as
// nothing says what it is.
func (k networkKind) check(n *ui.Network) error {
	purpose := util.OrZero(n.Purpose)
	if purpose == "" || k.has(n) {
		return nil
	}
	what := fmt.Sprintf("purpose %q", purpose)
	if vpnType := util.OrZero(n.VPNType); vpnType != "" {
		what += fmt.Sprintf(" and VPN type %q", vpnType)
	}
	advice := "no resource of this provider manages it"
	if i := slices.IndexFunc(networkKinds, func(other networkKind) bool { return other.has(n) }); i >= 0 {
		advice = "import it as " + networkKinds[i].resource
	}
	return fmt.Errorf("%s cannot manage network %q (%s), which has %s: %s. If it is already in the state as %s, "+
		"take it out with `terraform state rm`, which leaves the network alone",
		k.resource, util.OrZero(n.Name), n.ID, what, advice, k.resource)
}

func (k networkKind) read(ctx context.Context, client *ui.ApiClient, site, id string) (*ui.Network, error) {
	n, err := client.GetNetwork(ctx, site, id)
	if err != nil {
		return nil, err
	}
	if err := k.check(n); err != nil {
		return nil, err
	}
	return n, nil
}

func (k networkKind) list(ctx context.Context, client *ui.ApiClient, site string) ([]ui.Network, error) {
	all, err := client.ListNetwork(ctx, site)
	return slices.DeleteFunc(all, func(n ui.Network) bool { return !k.has(&n) }), err
}

func (k networkKind) readByName(ctx context.Context, client *ui.ApiClient, site, name string) (*ui.Network, error) {
	networks, err := k.list(ctx, client, site)
	if err != nil {
		return nil, err
	}
	networks = slices.DeleteFunc(networks, func(n ui.Network) bool { return util.OrZero(n.Name) != name })
	switch len(networks) {
	case 0:
		return nil, fmt.Errorf("no network named %q that %s manages", name, k.resource)
	case 1:
		return &networks[0], nil
	}
	ids := make([]string, len(networks))
	for i, n := range networks {
		ids[i] = n.ID
	}
	return nil, fmt.Errorf("%d networks are named %q, so import by ID: %s", len(ids), name, strings.Join(ids, ", "))
}

// backend is the kit's backend for the networks of this kind, without a name
// lookup.
func (k networkKind) backend(client *ui.ApiClient) resourcekit.Backend[ui.Network] {
	return resourcekit.Backend[ui.Network]{
		Read: func(ctx context.Context, site, id string) (*ui.Network, error) {
			return k.read(ctx, client, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			existing, err := k.read(ctx, client, site, id)
			if err != nil {
				return err
			}
			return client.DeleteNetwork(ctx, site, id, util.OrZero(existing.Name))
		},
		List: func(ctx context.Context, site string) ([]ui.Network, error) {
			return k.list(ctx, client, site)
		},
		GetID: func(s *ui.Network) string { return s.ID },
	}
}

// checkedPatch looks at what a network is before it changes it.
func checkedPatch[P any](
	client *ui.ApiClient, k networkKind, patch patchFunc[ui.Network, P],
) patchFunc[ui.Network, P] {
	return func(ctx context.Context, site, id string, p *P) (*ui.Network, error) {
		if _, err := k.read(ctx, client, site, id); err != nil {
			return nil, err
		}
		return patch(ctx, site, id, p)
	}
}
