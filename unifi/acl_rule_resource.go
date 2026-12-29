package unifi

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

type aclRuleKitResource struct {
	resourcekit.Resource[aclRuleKitModel, ui.ACLRule]
}

var (
	_ resource.Resource                     = &aclRuleKitResource{}
	_ resource.ResourceWithImportState      = &aclRuleKitResource{}
	_ resource.ResourceWithIdentity         = &aclRuleKitResource{}
	_ resource.ResourceWithConfigValidators = &aclRuleKitResource{}
	_ list.ListResource                     = &aclRuleKitResource{}
	_ list.ListResourceWithConfigure        = &aclRuleKitResource{}
)

func newAclRuleKitResource() *aclRuleKitResource {
	r := &aclRuleKitResource{}
	r.Spec = aclRuleKitSpec()
	r.SchemaSpec = aclRuleKitSchema()
	r.ListSurface = aclRuleKitList()
	return r
}

func NewAclRuleResource() resource.Resource { return newAclRuleKitResource() }

func NewAclRuleListResource() list.ListResource { return newAclRuleKitResource() }

func (r *aclRuleKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = aclRuleKitBackend(client.ApiClient)
	r.Spec.Patch = aclRulePatchBackend(client.ApiClient, aclRuleAllocatingCreate(
		client.CreateACLRule, client.ListACLRule, &client.aclIndexLocks))
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

// aclRuleAllocatingCreate gives a rule sent without an index the one after the
// site's last. The controller requires an index and does not choose one. The
// site's lock keeps parallel creates from choosing the same.
func aclRuleAllocatingCreate(
	create func(ctx context.Context, site string, in *ui.ACLRule) (*ui.ACLRule, error),
	list func(ctx context.Context, site string) ([]ui.ACLRule, error),
	locks *siteLocks,
) func(ctx context.Context, site string, in *ui.ACLRule) (*ui.ACLRule, error) {
	return func(ctx context.Context, site string, in *ui.ACLRule) (*ui.ACLRule, error) {
		defer locks.lock(site)()
		if in.ACLIndex != nil {
			return create(ctx, site, in)
		}
		rules, err := list(ctx, site)
		if err != nil {
			return nil, fmt.Errorf("listing ACL rules to choose a rule_index: %w", err)
		}
		var next int64
		for _, rule := range rules {
			next = max(next, util.OrZero(rule.ACLIndex)+1)
		}
		chosen := *in
		chosen.ACLIndex = &next
		return create(ctx, site, &chosen)
	}
}

func (r *aclRuleKitResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{aclRuleConfigValidator{}}
}

// aclRuleConfigValidator refuses at plan time what the controller refuses:
// api.err.AclRuleTypeMismatch, PortFilterNotAllowedWithoutProtocolFilter,
// MissingVlanForSwitchMacAcl and a side without its list.
type aclRuleConfigValidator struct{}

func (aclRuleConfigValidator) Description(context.Context) string {
	return "source, destination, protocol and network_id must fit the type of the rule"
}

func (v aclRuleConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (aclRuleConfigValidator) ValidateResource(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var kind, protocol, network types.String
	var enabled types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &kind)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("protocol"), &protocol)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("network_id"), &network)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("enabled"), &enabled)...)

	// The controller checks this only on an enabled rule, the default.
	if kind.ValueString() == "MAC" && network.IsNull() && (enabled.IsNull() || enabled.ValueBool()) {
		resp.Diagnostics.AddAttributeError(path.Root("network_id"), "Missing Network",
			"An enabled MAC rule needs the network_id of the network it applies in.")
	}

	for _, name := range []string{"source", "destination"} {
		var side types.Object
		at := path.Root(name)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, at, &side)...)
		checkMatchMembers(at, side, "type", map[string][]string{
			"CLIENT_MAC":   {"client_macs"},
			"NETWORK":      {"network_ids"},
			"IP_OR_SUBNET": {"ips"},
		}, &resp.Diagnostics)

		members := side.Attributes()
		match, _ := members["type"].(types.String)
		if isSet(kind) && isSet(match) && (kind.ValueString() == "MAC") != (match.ValueString() == "CLIENT_MAC") {
			resp.Diagnostics.AddAttributeError(at.AtName("type"), "Wrong Match For The Rule Type", fmt.Sprintf(
				"A MAC rule matches CLIENT_MAC on both sides, and an IPV4 or IPV6 rule NETWORK or IP_OR_SUBNET. "+
					"This %s rule has %s.", kind.ValueString(), match.ValueString()))
		}
		if isSet(members["ports"]) && !kind.IsUnknown() && !protocol.IsUnknown() &&
			(kind.ValueString() != aclRuleTypeIPv4 || protocol.IsNull() ||
				protocol.ValueString() == aclRuleProtocolAll) {
			resp.Diagnostics.AddAttributeError(at.AtName("ports"), "Ports Without A Protocol",
				"ports needs an IPV4 rule with protocol TCP, UDP or TCP_AND_UDP.")
		}
	}
}
