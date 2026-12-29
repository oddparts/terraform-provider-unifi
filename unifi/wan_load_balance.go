package unifi

import (
	"slices"

	ui "oddparts.dev/go-unifi/unifi"
)

// wanProviderLoadBalanceType is what the provider sends for a WAN created
// without load_balance.type on a release that refuses the create without
// one. It is the provider's choice, not a controller default: Network 11 has
// none. failover-only is stored with no weight on every release and does not
// change how traffic is distributed.
const wanProviderLoadBalanceType = "failover-only"

// wanRequiresLoadBalanceType reports whether the release go-unifi measured
// for version refuses a WAN create without wan_load_balance_type.
func wanRequiresLoadBalanceType(version string) bool {
	return slices.Contains(
		ui.BehaviorFor(version).RequiredOnCreateWhen["Network"]["purpose=wan"],
		"wan_load_balance_type")
}
