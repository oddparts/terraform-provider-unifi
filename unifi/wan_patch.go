package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// wanPatch is the SDK's patch with the members it lacks.
type wanPatch struct {
	ui.WANPatch
	Purpose            ui.Opt[string] `json:"purpose,omitzero"`
	HiddenID           ui.Opt[string] `json:"attr_hidden_id,omitzero"`
	MACOverrideEnabled ui.Opt[bool]   `json:"mac_override_enabled,omitzero"`
	SingleNetworkLAN   ui.Opt[string] `json:"single_network_lan,omitzero"`
}

type wanChange = resourcekit.Change[wanKitModel]

// wanPatchBackend creates a WAN, or takes over the one that already has its
// network group. Taking over writes what the configuration sets, and the rest
// keeps the value it has.
func wanPatchBackend(client *ui.ApiClient) resourcekit.Patcher[wanKitModel, ui.Network] {
	patch := keepingV1(client, "networkconf", func(ctx context.Context, site, id string, p *wanPatch) (*ui.Network, error) {
		updated, err := sendWAN(ctx, client, http.MethodPut, site, "/"+url.PathEscape(id), p)
		if err != nil || updated != nil {
			return updated, err
		}
		return client.GetNetwork(ctx, site, id)
	}, client.GetNetwork, keepRules{
		"wan_dhcp_options":   {by: "optionNumber"},
		"wan_dhcpv6_options": {by: "optionNumber"},
	})
	return resourcekit.PatchBackend[wanKitModel, ui.Network, wanPatch]{
		Create: func(ctx context.Context, site string, c wanChange, p *wanPatch) (*ui.Network, error) {
			if !known(c.Plan.IPAliases) {
				p.WANIPAliases = ui.OptSlice[string]{} // a null list encodes as an empty one
			}
			if p.Enabled.IsZero() {
				p.Enabled = ui.Set(true) // an adopted WAN keeps its own
			}
			body, err := wanCreateBody(p, client.Version())
			if err != nil {
				return nil, err
			}
			return sendWAN(ctx, client, http.MethodPost, site, "", body)
		},
		Adopt: func(ctx context.Context, site string, refused error, _ wanChange, p *wanPatch) (*ui.Network, error) {
			if !strings.Contains(refused.Error(), "WanConfigurationForNetworkGroupAlreadyExists") {
				return nil, refused
			}
			group, _ := p.WANNetworkGroup.Get()
			id, err := wanInNetworkGroup(ctx, client, site, group)
			if err != nil {
				return nil, err
			}
			adopted, err := patch(ctx, site, id, p)
			if err == nil {
				markWANAdopted(ctx)
			}
			return adopted, err
		},
		Patch: checkedPatch(client, wanNetworks, patch),
		// See wanWriteGroup.
		Always: []string{"purpose", "wan_networkgroup", "attr_hidden_id"},
	}
}

// sendWAN writes one WAN and returns the controller's answer, nil if empty.
func sendWAN(ctx context.Context, client *ui.ApiClient, method, site, suffix string, body any) (*ui.Network, error) {
	var answer struct {
		Data []ui.Network `json:"data"`
	}
	path := "api/s/" + url.PathEscape(site) + "/rest/networkconf" + suffix
	if err := client.Do(ctx, method, path, body, &answer); err != nil {
		return nil, err
	}
	if len(answer.Data) == 0 {
		return nil, nil
	}
	return &answer.Data[0], nil
}

// wanCreateBody is p as the SDK completes a new WAN, plus the three members its
// create leaves out.
func wanCreateBody(p *wanPatch, version string) (map[string]any, error) {
	encoded, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("encode the new WAN: %w", err)
	}
	var wan ui.WANCreate
	if err := json.Unmarshal(encoded, &wan); err != nil {
		return nil, fmt.Errorf("build the new WAN: %w", err)
	}
	if wan.WANLoadBalanceType == nil && wanRequiresLoadBalanceType(version) {
		balance := wanProviderLoadBalanceType
		wan.WANLoadBalanceType = &balance
	}
	if encoded, err = json.Marshal(wan); err != nil {
		return nil, fmt.Errorf("encode the new WAN: %w", err)
	}
	body := map[string]any{}
	if err := json.Unmarshal(encoded, &body); err != nil {
		return nil, fmt.Errorf("build the new WAN: %w", err)
	}
	if group, ok := p.HiddenID.Get(); ok {
		body["attr_hidden_id"] = group
	}
	if enabled, ok := p.MACOverrideEnabled.Get(); ok {
		body["mac_override_enabled"] = enabled
	}
	if lan, ok := p.SingleNetworkLAN.Get(); ok {
		body["single_network_lan"] = lan
	}
	return body, nil
}

func wanInNetworkGroup(ctx context.Context, client *ui.ApiClient, site, group string) (string, error) {
	networks, err := client.ListNetwork(ctx, site)
	if err != nil {
		return "", err
	}
	for _, n := range networks {
		if util.OrZero(n.Purpose) == ui.PurposeWAN && n.WANNetworkGroup != nil && *n.WANNetworkGroup == group {
			return n.ID, nil
		}
	}
	return "", fmt.Errorf("existing WAN network (group %s) not found despite creation conflict", group)
}

// wanWriteGroup sends the network group on every write: the controller refuses
// a second uplink written as "WAN". attr_hidden_id mirrors it.
func wanWriteGroup(_ context.Context, c wanChange, p *wanPatch) diag.Diagnostics {
	group := c.Next.Networkgroup.ValueString()
	if group == "" {
		group = "WAN"
	}
	p.Purpose, p.WANNetworkGroup, p.HiddenID = ui.Set(ui.PurposeWAN), ui.Set(group), ui.Set(group)
	return nil
}

func wanReadGroup(
	_ context.Context, sdk *ui.Network, _ resourcekit.Received[wanKitModel], model *wanKitModel,
) diag.Diagnostics {
	model.Networkgroup = types.StringValue("WAN")
	if group := sdk.WANNetworkGroup; group != nil && *group != "" {
		model.Networkgroup = types.StringValue(*group)
	}
	return nil
}

// wanWriteLANOptions reads the configuration, because the controller reports
// mac_override_enabled for no WAN and the plan then holds a false nobody set.
func wanWriteLANOptions(_ context.Context, c wanChange, p *wanPatch) diag.Diagnostics {
	putBool(&p.MACOverrideEnabled, c.Config.MACOverrideEnabled)
	putString(&p.SingleNetworkLAN, c.Config.SingleNetworkLAN)
	return nil
}

func wanReadLANOptions(
	_ context.Context, sdk *ui.Network, _ resourcekit.Received[wanKitModel], model *wanKitModel,
) diag.Diagnostics {
	model.MACOverrideEnabled = types.BoolValue(util.OrZero(sdk.MACOverrideEnabled))
	model.SingleNetworkLAN = types.StringPointerValue(sdk.SingleNetworkLan)
	return nil
}

// wanWriteDsliteHost sends an empty host as "": a WAN refused every null tried.
func wanWriteDsliteHost(_ context.Context, c wanChange, p *wanPatch) diag.Diagnostics {
	putString(&p.WANDsliteRemoteHost, c.Plan.WANDsliteRemoteHost)
	if auto := c.Plan.WANDsliteRemoteHostAuto; known(auto) {
		p.WANDsliteRemoteHostAuto = ui.Set(auto.ValueBool())
	}
	return nil
}

// wanReadDsliteHost keeps a configured auto after a write, because the
// controller can turn it back on. The next refresh shows the stored value.
func wanReadDsliteHost(
	_ context.Context, sdk *ui.Network, in resourcekit.Received[wanKitModel], model *wanKitModel,
) diag.Diagnostics {
	model.WANDsliteRemoteHost = types.StringNull()
	if host := sdk.WANDsliteRemoteHost; host != nil && *host != "" {
		model.WANDsliteRemoteHost = types.StringValue(*host)
	}
	model.WANDsliteRemoteHostAuto = types.BoolValue(util.OrZero(sdk.WANDsliteRemoteHostAuto))
	if in.Written && known(in.Known.WANDsliteRemoteHostAuto) {
		model.WANDsliteRemoteHostAuto = in.Known.WANDsliteRemoteHostAuto
	}
	return nil
}

type wanObject = func(*wanKitModel) *types.Object

// wanWriteBlock writes a nested attribute whose members are separate keys. write
// gets the planned block and the stored one, which is all null on a create.
func wanWriteBlock[B any](
	at wanObject, write func(ctx context.Context, now, was B, p *wanPatch) diag.Diagnostics,
) func(context.Context, wanChange, *wanPatch) diag.Diagnostics {
	return func(ctx context.Context, c wanChange, p *wanPatch) diag.Diagnostics {
		if !known(*at(c.Plan)) {
			return nil
		}
		var now, was B
		diags := at(c.Plan).As(ctx, &now, basetypes.ObjectAsOptions{})
		if c.Prior != nil && known(*at(c.Prior)) {
			diags.Append(at(c.Prior).As(ctx, &was, basetypes.ObjectAsOptions{})...)
		}
		if diags.HasError() {
			return diags
		}
		diags.Append(write(ctx, now, was, p)...)
		return diags
	}
}

func wanReadBlock(
	at wanObject, read func(context.Context, *ui.Network, types.Object) (types.Object, diag.Diagnostics),
) func(context.Context, *ui.Network, resourcekit.Received[wanKitModel], *wanKitModel) diag.Diagnostics {
	return func(
		ctx context.Context, sdk *ui.Network, in resourcekit.Received[wanKitModel], model *wanKitModel,
	) diag.Diagnostics {
		object, diags := read(ctx, sdk, *at(&in.Known))
		*at(model) = object
		return diags
	}
}

// clearRemoved writes the zero value over a member that left the
// configuration, for one the controller was measured to clear that way.
func clearRemoved[T any](to *ui.Opt[T], now, was attr.Value) {
	if now.IsNull() && !was.IsNull() {
		var zero T
		*to = ui.Set(zero)
	}
}

func wanWriteVLAN(_ context.Context, now, _ vlanModel, p *wanPatch) diag.Diagnostics {
	putBool(&p.WANVLANEnabled, now.Enabled)
	putInt64(&p.WANVLAN, now.ID)
	return nil
}

func wanWriteEgressQoS(_ context.Context, now, _ egressQosModel, p *wanPatch) diag.Diagnostics {
	putBool(&p.WANEgressQOSEnabled, now.Enabled)
	putInt64(&p.WANEgressQOS, now.Priority)
	return nil
}

func wanWriteDNS(_ context.Context, now, was dnsModel, p *wanPatch) diag.Diagnostics {
	putString(&p.WANDNS1, now.Primary)
	putString(&p.WANDNS2, now.Secondary)
	putString(&p.WANIPV6DNS1, now.IPv6Primary)
	putString(&p.WANIPV6DNS2, now.IPv6Secondary)
	putString(&p.WANDNSPreference, now.Preference)
	putString(&p.WANIPV6DNSPreference, now.IPv6Preference)
	clearRemoved(&p.WANDNS2, now.Secondary, was.Secondary)
	clearRemoved(&p.WANIPV6DNS1, now.IPv6Primary, was.IPv6Primary)
	clearRemoved(&p.WANIPV6DNS2, now.IPv6Secondary, was.IPv6Secondary)
	return nil
}

func wanWriteDHCP(ctx context.Context, now, was dhcpWanModel, p *wanPatch) diag.Diagnostics {
	putInt64(&p.WANDHCPCos, now.CoS)
	return wanWriteOptions(ctx, &p.WANDHCPOptions, now.Options, was.Options,
		func(o dhcpOptionModel) ui.NetworkWANDHCPOptions {
			return ui.NetworkWANDHCPOptions{
				OptionNumber: o.OptionNumber.ValueInt64Pointer(), Value: o.Value.ValueStringPointer(),
			}
		})
}

func wanWriteDHCPv6(ctx context.Context, now, was dhcpv6WanModel, p *wanPatch) diag.Diagnostics {
	putInt64(&p.WANDHCPv6Cos, now.CoS)
	putInt64(&p.WANDHCPv6PDSize, now.PDSize)
	putBool(&p.WANDHCPv6PDSizeAuto, now.PDSizeAuto)
	putString(&p.IPV6WANDelegationType, now.DelegationType)
	return wanWriteOptions(ctx, &p.WANDHCPv6Options, now.Options, was.Options,
		func(o dhcpOptionModel) ui.NetworkWANDHCPv6Options {
			return ui.NetworkWANDHCPv6Options{
				OptionNumber: o.OptionNumber.ValueInt64Pointer(), Value: o.Value.ValueStringPointer(),
			}
		})
}

func wanWriteOptions[E any](
	ctx context.Context, to *ui.OptSlice[E], now, was types.List, encode func(dhcpOptionModel) E,
) diag.Diagnostics {
	if now.IsUnknown() || now.IsNull() && was.IsNull() {
		return nil
	}
	var options []dhcpOptionModel
	diags := now.ElementsAs(ctx, &options, false)
	encoded := make([]E, 0, len(options))
	for _, option := range options {
		encoded = append(encoded, encode(option))
	}
	*to = ui.SetSlice(encoded)
	return diags
}

func wanWriteSmartQ(_ context.Context, now, was smartqModel, p *wanPatch) diag.Diagnostics {
	putBool(&p.WANSmartQEnabled, now.Enabled)
	putInt64(&p.WANSmartQUpRate, now.UpRate)
	putInt64(&p.WANSmartQDownRate, now.DownRate)
	clearRemoved(&p.WANSmartQUpRate, now.UpRate, was.UpRate)
	clearRemoved(&p.WANSmartQDownRate, now.DownRate, was.DownRate)
	return nil
}

func wanWriteUPnP(_ context.Context, now, _ upnpModel, p *wanPatch) diag.Diagnostics {
	putBool(&p.UPnPEnabled, now.Enabled)
	putString(&p.UPnPWANInterface, now.WANInterface)
	putBool(&p.UPnPNatPMPEnabled, now.NatPMPEnabled)
	putBool(&p.UPnPSecureMode, now.SecureMode)
	return nil
}

func wanWriteLoadBalance(_ context.Context, now, _ loadBalanceModel, p *wanPatch) diag.Diagnostics {
	putString(&p.WANLoadBalanceType, now.Type)
	putInt64(&p.WANLoadBalanceWeight, now.Weight)
	putInt64(&p.WANFailoverPriority, now.FailoverPriority)
	return nil
}

func wanWriteIGMPProxy(_ context.Context, now, _ igmpProxyModel, p *wanPatch) diag.Diagnostics {
	putString(&p.IGMPProxyFor, now.Downstream)
	putBool(&p.IGMPProxyUpstream, now.Upstream)
	return nil
}

func wanWriteProviderCapabilities(
	_ context.Context, now, _ providerCapabilitiesModel, p *wanPatch,
) diag.Diagnostics {
	var capabilities ui.NetworkWANProviderCapabilities
	if known(now.DownloadKbps) {
		capabilities.DownloadKilobitsPerSecond = now.DownloadKbps.ValueInt64Pointer()
	}
	if known(now.UploadKbps) {
		capabilities.UploadKilobitsPerSecond = now.UploadKbps.ValueInt64Pointer()
	}
	if capabilities != (ui.NetworkWANProviderCapabilities{}) {
		p.WANProviderCapabilities = ui.Set(capabilities)
	}
	return nil
}
