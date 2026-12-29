package unifi

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/metatest"
)

// The policy spells these validators out by hand, so a new SDK that moves a
// limit does not move them.
func TestHandWrittenValidatorsMatchTheSDK(t *testing.T) {
	ctx := context.Background()
	constraints := metatest.Constraints("unifi")
	served := buildSchemaSnapshot(ctx, t).Resources
	for _, hand := range []struct{ resource, attribute, sdkType, wire string }{
		{"unifi_network", "vlan", "Network", "vlan"},
		{"unifi_vpn_server", "wireguard.port", "Network", "local_port"},
		{"unifi_vpn_server", "openvpn.port", "Network", "local_port"},
		{"unifi_vpn_client", "wireguard.peer.port", "Network", "wireguard_client_peer_port"},
		{"unifi_wlan", "schedule.day_of_week", "WLANScheduleWithDuration", "start_days_of_week"},
	} {
		constraint := constraints[hand.sdkType][hand.wire]
		var want string
		switch {
		case constraint.HasBounds:
			want = behaviourDescription(ctx, int64validator.Between(constraint.Min, constraint.Max))
		case len(constraint.Values) > 0:
			want = behaviourDescription(ctx, stringvalidator.OneOf(constraint.Values...))
		default:
			t.Errorf("the SDK has no limit for %s.%s", hand.sdkType, hand.wire)
			continue
		}
		if got := served[hand.resource].Attributes[hand.attribute].Validators; !slices.Contains(got, want) {
			t.Errorf("%s.%s has validators %v, want %q", hand.resource, hand.attribute, got, want)
		}
	}
}
