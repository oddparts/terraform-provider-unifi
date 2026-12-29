package unifi

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/iptypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_traffic_route "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_traffic_route"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// destinationIPModel describes a nested destination.ip entry.
type destinationIPModel struct {
	Address types.String `tfsdk:"address"`
	Ports   types.List   `tfsdk:"ports"`
}

func (m destinationIPModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"address": types.StringType,
		"ports":   types.ListType{ElemType: types.StringType},
	}
}

// sourceNetworkModel describes a nested source.networks entry.
type sourceNetworkModel struct {
	ID types.String `tfsdk:"id"`
}

func (m sourceNetworkModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{"id": types.StringType}
}

// sourceClientModel describes a nested source.clients entry.
type sourceClientModel struct {
	MAC types.String `tfsdk:"mac"`
}

func (m sourceClientModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{"mac": types.StringType}
}

// sourceModel describes the nested source attribute.
type sourceModel struct {
	Networks types.List `tfsdk:"networks"`
	Clients  types.List `tfsdk:"clients"`
}

func (m sourceModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"networks": types.ListType{
			ElemType: types.ObjectType{AttrTypes: sourceNetworkModel{}.AttributeTypes()},
		},
		"clients": types.ListType{
			ElemType: types.ObjectType{AttrTypes: sourceClientModel{}.AttributeTypes()},
		},
	}
}

// destinationModel describes the nested destination attribute.
type destinationModel struct {
	Domain types.List `tfsdk:"domain"`
	IP     types.List `tfsdk:"ip"`
	Region types.List `tfsdk:"region"`
}

func (m destinationModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"domain": types.ListType{ElemType: types.StringType},
		"ip": types.ListType{
			ElemType: types.ObjectType{AttrTypes: destinationIPModel{}.AttributeTypes()},
		},
		"region": types.ListType{ElemType: types.StringType},
	}
}

func trafficRouteKitSpec() resourcekit.Spec[trafficRouteKitModel, ui.TrafficRoute] {
	return resourcekit.Spec[trafficRouteKitModel, ui.TrafficRoute]{
		Patch:    trafficRoutePatchBackend(nil),
		TypeName: "traffic_route",
		Subject:  "Traffic Route",
		ID:       func(m *trafficRouteKitModel) *types.String { return &m.ID },
		Site:     func(m *trafficRouteKitModel) *types.String { return &m.Site },
		Timeouts: func(m *trafficRouteKitModel) *timeouts.Value { return &m.Timeouts },
		// Prefetch is bound in Configure, where the client exists.
		Fields: resourcekit.Override(trafficRouteGenFields(), []resourcekit.Field[trafficRouteKitModel, ui.TrafficRoute]{
			// Computed-only: go-unifi publishes no write evidence for it.
			resourcekit.ReadOnly[trafficRouteKitModel, ui.TrafficRoute](
				resourcekit.ObjectField[trafficRouteKitModel, ui.TrafficRoute, ui.TrafficRouteCloudTemplate]{
					Wire:      "cloud_template",
					Model:     func(m *trafficRouteKitModel) *types.Object { return &m.CloudTemplate },
					SDK:       func(s *ui.TrafficRoute) **ui.TrafficRouteCloudTemplate { return &s.CloudTemplate },
					AttrTypes: cloudTemplateAttrTypes,
					Encode: func(context.Context, types.Object) (*ui.TrafficRouteCloudTemplate, diag.Diagnostics) {
						return nil, nil
					},
					Decode: func(_ context.Context, e *ui.TrafficRouteCloudTemplate) (types.Object, diag.Diagnostics) {
						return cloudTemplateObject(cloudTemplateValues(*e))
					},
					Elide: resourcekit.KeepZero,
				}),
			resourcekit.CustomField[trafficRouteKitModel, ui.TrafficRoute, ui.TrafficRoutePatch]{
				Wires: []string{"network_id"},
				Write: trafficRouteWriteNetwork,
				Read:  trafficRouteReadNetwork,
			},
			resourcekit.Patched(resourcekit.StringLikeField[trafficRouteKitModel, ui.TrafficRoute, iptypes.IPAddress]{
				Wire:  "next_hop",
				Model: func(m *trafficRouteKitModel) *iptypes.IPAddress { return &m.NextHop },
				SDK:   func(s *ui.TrafficRoute) **string { return &s.NextHop },
				New: func(v basetypes.StringValue) iptypes.IPAddress {
					return iptypes.IPAddress{StringValue: v}
				},
				Elide: resourcekit.NullZero,
			}, func(p *ui.TrafficRoutePatch) *ui.Opt[string] { return &p.NextHop }, resourcekit.ClearDelete),
			resourcekit.CustomField[trafficRouteKitModel, ui.TrafficRoute, ui.TrafficRoutePatch]{
				Wires: []string{"domains", "regions", "ip_addresses", "ip_ranges", "matching_target"},
				Write: trafficRouteWriteDestination,
				Read:  trafficRouteReadDestination,
			},
			resourcekit.CustomField[trafficRouteKitModel, ui.TrafficRoute, ui.TrafficRoutePatch]{
				Wires: []string{"target_devices"},
				Write: trafficRouteWriteSource,
				Read:  trafficRouteReadSource,
			},
		}),
		// The identity accessors are seeded here rather than left to Configure,
		// which replaces this whole Backend with the client-bound one. They are
		// struct accessors and need no client, so ToModel works on a spec that
		// has never been configured -- which is how every unit test reaches it.
		Backend: resourcekit.Backend[ui.TrafficRoute]{
			GetID: func(s *ui.TrafficRoute) string { return s.ID },
			SetID: func(s *ui.TrafficRoute, id string) { s.ID = id },
		},
	}
}

// trafficRouteWriteNetwork names the primary WAN when no network is planned.
func trafficRouteWriteNetwork(
	ctx context.Context, c resourcekit.Change[trafficRouteKitModel], p *ui.TrafficRoutePatch,
) diag.Diagnostics {
	var diags diag.Diagnostics
	id := c.Next.NetworkID.ValueString()
	if id == "" {
		found, err := trafficRouteDefaultWAN(ctx, c.Prefetched)
		if err != nil {
			diags.AddError("Error Finding Default WAN Network", resourcekit.DiagErrorText(err))
			return diags
		}
		id = found
	}
	p.NetworkID = ui.Set(id)
	return diags
}

// trafficRouteReadNetwork keeps an empty network_id while the route still goes
// out of the WAN the empty value stands for.
func trafficRouteReadNetwork(
	ctx context.Context, sdk *ui.TrafficRoute, in resourcekit.Received[trafficRouteKitModel], m *trafficRouteKitModel,
) diag.Diagnostics {
	m.NetworkID = types.StringValue(util.OrZero(sdk.NetworkID))
	known := in.Known.NetworkID
	if known.IsNull() || known.IsUnknown() || known.ValueString() != "" {
		return nil
	}
	if id, err := trafficRouteDefaultWAN(ctx, in.Prefetched); err == nil && id == util.OrZero(sdk.NetworkID) {
		m.NetworkID = known
	}
	return nil
}

func trafficRouteDefaultWAN(ctx context.Context, prefetched any) (string, error) {
	lookup, ok := prefetched.(func(context.Context) (string, error))
	if !ok {
		return "", errors.New("the traffic_route resource was configured without a network lookup")
	}
	return lookup(ctx)
}

// trafficRouteWriteDestination writes all four lists, so that the kinds the
// destination does not use are emptied: the controller refuses an update that
// lacks one. If several kinds are configured, ip outranks region, and region
// outranks domain.
func trafficRouteWriteDestination(
	ctx context.Context, c resourcekit.Change[trafficRouteKitModel], p *ui.TrafficRoutePatch,
) diag.Diagnostics {
	route, diags := trafficRouteDestination(ctx, c.Next.Destination)
	if diags.HasError() {
		return diags
	}
	p.MatchingTarget = ui.Set(util.OrZero(route.MatchingTarget))
	if c.Next.Destination.IsNull() && (c.Prior == nil || c.Prior.Destination.IsNull()) {
		return diags
	}
	p.Domains = ui.SetSlice(route.Domains)
	p.Regions = ui.SetSlice(route.Regions)
	p.IPAddresses = ui.SetSlice(route.IPAddresses)
	p.IPRanges = ui.SetSlice(route.IPRanges)
	return diags
}

// trafficRouteReadDestination keeps the configured form when it means what the
// controller reports: the wire has no order between addresses and ranges, and
// no spaces in a range.
func trafficRouteReadDestination(
	ctx context.Context, sdk *ui.TrafficRoute, in resourcekit.Received[trafficRouteKitModel], m *trafficRouteKitModel,
) diag.Diagnostics {
	answer, diags := trafficRouteDestinationFromAPI(ctx, sdk)
	m.Destination = answer
	known := in.Known.Destination
	if known.IsNull() || known.IsUnknown() || trafficRouteRangeHasPorts(ctx, known) {
		return diags
	}
	sent, d := trafficRouteDestination(ctx, known)
	if d.HasError() {
		return diags
	}
	if same, d := trafficRouteDestinationFromAPI(ctx, sent); !d.HasError() && same.Equal(answer) {
		m.Destination = known
	}
	return diags
}

// trafficRouteRangeHasPorts reports ports on an address range, which the wire
// cannot hold.
func trafficRouteRangeHasPorts(ctx context.Context, destination types.Object) bool {
	var dest destinationModel
	var ips []destinationIPModel
	if destination.As(ctx, &dest, basetypes.ObjectAsOptions{}).HasError() || dest.IP.ElementsAs(ctx, &ips, false).HasError() {
		return false
	}
	return slices.ContainsFunc(ips, func(ip destinationIPModel) bool {
		return strings.Contains(ip.Address.ValueString(), "-") && len(ip.Ports.Elements()) > 0
	})
}

func trafficRouteWriteSource(
	ctx context.Context, c resourcekit.Change[trafficRouteKitModel], p *ui.TrafficRoutePatch,
) diag.Diagnostics {
	var diags diag.Diagnostics
	if devices, ok := trafficRouteTargetDevicesToAPI(ctx, &diags, c.Next.Source); ok {
		p.TargetDevices = ui.SetSlice(devices)
	}
	return diags
}

// trafficRouteReadSource keeps a configured source that names nobody, which the
// controller stores as every client.
func trafficRouteReadSource(
	ctx context.Context, sdk *ui.TrafficRoute, in resourcekit.Received[trafficRouteKitModel], m *trafficRouteKitModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	m.Source = trafficRouteSourceFromAPI(ctx, &diags, sdk)
	known := in.Known.Source
	if known.IsNull() || known.IsUnknown() {
		return diags
	}
	var d diag.Diagnostics
	devices, ok := trafficRouteTargetDevicesToAPI(ctx, &d, known)
	if ok && trafficRouteSourceFromAPI(ctx, &d, &ui.TrafficRoute{TargetDevices: devices}).Equal(m.Source) {
		m.Source = known
	}
	return diags
}

// trafficRouteAllClients is the target_devices entry meaning "every client",
// which is what an absent source means.
const trafficRouteAllClients = "ALL_CLIENTS"

// trafficRouteDestination spreads the object's three members over the four
// arrays and sets the discriminator. No destination is all traffic.
func trafficRouteDestination(ctx context.Context, object types.Object) (*ui.TrafficRoute, diag.Diagnostics) {
	var diags diag.Diagnostics
	route := &ui.TrafficRoute{MatchingTarget: new("INTERNET")}
	if object.IsNull() || object.IsUnknown() {
		return route, diags
	}

	var dest destinationModel
	diags.Append(object.As(ctx, &dest, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return route, diags
	}

	if !dest.Domain.IsNull() && !dest.Domain.IsUnknown() {
		route.MatchingTarget = new("DOMAIN")
		var domains []string
		diags.Append(dest.Domain.ElementsAs(ctx, &domains, false)...)
		if diags.HasError() {
			return route, diags
		}
		route.Domains = make([]ui.TrafficRouteDomains, len(domains))
		for i, d := range domains {
			route.Domains[i] = ui.TrafficRouteDomains{Domain: new(d)}
		}
	}

	if !dest.Region.IsNull() && !dest.Region.IsUnknown() {
		route.MatchingTarget = new("REGION")
		var regions []string
		diags.Append(dest.Region.ElementsAs(ctx, &regions, false)...)
		route.Regions = regions
	}

	if !dest.IP.IsNull() && !dest.IP.IsUnknown() {
		route.MatchingTarget = new("IP")
		var ips []destinationIPModel
		diags.Append(dest.IP.ElementsAs(ctx, &ips, false)...)
		if diags.HasError() {
			return route, diags
		}
		addresses, ranges, ok := trafficRouteDestinationIPToAPI(ctx, &diags, ips)
		if !ok {
			return route, diags
		}
		route.IPAddresses = append(route.IPAddresses, addresses...)
		route.IPRanges = append(route.IPRanges, ranges...)
	}

	return route, diags
}

// trafficRouteDestinationIPToAPI splits destination.ip into the two observed
// arrays: an entry containing a hyphen becomes an ip_ranges record and anything
// else an ip_addresses one, and only an ip_addresses entry carries ports.
//
// ok is false when a port could not be parsed, which is the one condition that
// aborted the whole conversion before this was a function of its own. The
// partial result is returned with it and the caller discards it.
func trafficRouteDestinationIPToAPI(
	ctx context.Context,
	diags *diag.Diagnostics,
	ips []destinationIPModel,
) ([]ui.TrafficRouteIPAddresses, []ui.TrafficRouteIPRanges, bool) {
	var addresses []ui.TrafficRouteIPAddresses
	var ranges []ui.TrafficRouteIPRanges

	for _, ip := range ips {
		address := ip.Address.ValueString()

		if strings.Contains(address, "-") {
			parts := strings.SplitN(address, "-", 2)
			entry := ui.TrafficRouteIPRanges{
				Start:   new(strings.TrimSpace(parts[0])),
				Stop:    new(strings.TrimSpace(parts[1])),
				Version: new(ui.TrafficRouteIPVersionV4),
			}
			if ipAddr, err := netip.ParseAddr(util.OrZero(entry.Start)); err == nil && ipAddr.Is6() {
				entry.Version = new(ui.TrafficRouteIPVersionV6)
			}
			ranges = append(ranges, entry)
			continue
		}

		entry := ui.TrafficRouteIPAddresses{
			Address: new(address),
			Version: new(ui.TrafficRouteIPVersionV4),
		}
		if ipAddr, err := netip.ParseAddr(address); err == nil && ipAddr.Is6() {
			entry.Version = new(ui.TrafficRouteIPVersionV6)
		}

		if !ip.Ports.IsNull() && !ip.Ports.IsUnknown() {
			var portStrs []string
			diags.Append(ip.Ports.ElementsAs(ctx, &portStrs, false)...)
			for _, ps := range portStrs {
				if strings.Contains(ps, "-") {
					rangeParts := strings.SplitN(ps, "-", 2)
					start, err1 := strconv.ParseInt(strings.TrimSpace(rangeParts[0]), 10, 64)
					stop, err2 := strconv.ParseInt(strings.TrimSpace(rangeParts[1]), 10, 64)
					if err1 != nil || err2 != nil {
						diags.AddError(
							"Invalid Port Range",
							fmt.Sprintf("could not parse port range %q", ps),
						)
						return nil, nil, false
					}
					entry.PortRanges = append(entry.PortRanges, ui.TrafficRoutePortRanges{
						Start: &start,
						Stop:  &stop,
					})
					continue
				}
				port, err := strconv.ParseInt(strings.TrimSpace(ps), 10, 64)
				if err != nil {
					diags.AddError("Invalid Port", fmt.Sprintf("could not parse port %q", ps))
					return nil, nil, false
				}
				entry.Ports = append(entry.Ports, port)
			}
		}

		addresses = append(addresses, entry)
	}

	return addresses, ranges, true
}

// trafficRouteTargetDevicesToAPI partitions source.clients and source.networks
// into the one observed array, each entry carrying its own type discriminator.
// A source naming nothing and an absent source both mean every client.
//
// ok is false when the source object could not be read, which is the one
// condition that aborted the whole conversion. A member that could not be read
// only records its diagnostic, as it did before.
func trafficRouteTargetDevicesToAPI(
	ctx context.Context,
	diags *diag.Diagnostics,
	source types.Object,
) ([]ui.TrafficRouteTargetDevices, bool) {
	allClients := []ui.TrafficRouteTargetDevices{{Type: new(trafficRouteAllClients)}}
	if source.IsNull() || source.IsUnknown() {
		return allClients, true
	}

	var src sourceModel
	diags.Append(source.As(ctx, &src, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, false
	}

	var devices []ui.TrafficRouteTargetDevices

	if !src.Networks.IsNull() && !src.Networks.IsUnknown() {
		var networks []sourceNetworkModel
		diags.Append(src.Networks.ElementsAs(ctx, &networks, false)...)
		for _, n := range networks {
			devices = append(devices, ui.TrafficRouteTargetDevices{
				NetworkID: new(n.ID.ValueString()),
				Type:      new("NETWORK"),
			})
		}
	}

	if !src.Clients.IsNull() && !src.Clients.IsUnknown() {
		var clients []sourceClientModel
		diags.Append(src.Clients.ElementsAs(ctx, &clients, false)...)
		for _, c := range clients {
			devices = append(devices, ui.TrafficRouteTargetDevices{
				ClientMAC: new(c.MAC.ValueString()),
				Type:      new("CLIENT"),
			})
		}
	}

	if len(devices) == 0 {
		return allClients, true
	}
	return devices, true
}

// trafficRouteDestinationFromAPI rebuilds the object from the four arrays.
// An all-empty read is a null object, which is what NullZero records.
func trafficRouteDestinationFromAPI(
	ctx context.Context,
	route *ui.TrafficRoute,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	if len(route.Domains) == 0 && len(route.Regions) == 0 &&
		len(route.IPAddresses) == 0 && len(route.IPRanges) == 0 {
		return types.ObjectNull(destinationModel{}.AttributeTypes()), diags
	}

	domains := types.ListNull(types.StringType)
	if len(route.Domains) > 0 {
		elements := make([]attr.Value, len(route.Domains))
		for i, dom := range route.Domains {
			elements[i] = types.StringValue(util.OrZero(dom.Domain))
		}
		list, d := types.ListValue(types.StringType, elements)
		diags.Append(d...)
		domains = list
	}

	regions := types.ListNull(types.StringType)
	if len(route.Regions) > 0 {
		elements := make([]attr.Value, len(route.Regions))
		for i, reg := range route.Regions {
			elements[i] = types.StringValue(reg)
		}
		list, d := types.ListValue(types.StringType, elements)
		diags.Append(d...)
		regions = list
	}

	object, d := types.ObjectValueFrom(ctx, destinationModel{}.AttributeTypes(), destinationModel{
		Domain: domains,
		IP:     trafficRouteDestinationIPFromAPI(ctx, &diags, route),
		Region: regions,
	})
	diags.Append(d...)
	return object, diags
}

// trafficRouteDestinationIPFromAPI merges the two observed arrays back into the
// one released list. An ip_ranges record reads as "start-stop" and carries no
// ports; an ip_addresses record reads as its address, with Ports and PortRanges
// rendered into the one ports list. Addresses come before ranges, which is the
// order the write does not preserve and the read therefore imposes.
func trafficRouteDestinationIPFromAPI(
	ctx context.Context,
	diags *diag.Diagnostics,
	route *ui.TrafficRoute,
) types.List {
	elementType := types.ObjectType{AttrTypes: destinationIPModel{}.AttributeTypes()}
	if len(route.IPAddresses) == 0 && len(route.IPRanges) == 0 {
		return types.ListNull(elementType)
	}

	var ipElements []attr.Value

	for _, addr := range route.IPAddresses {
		var portStrings []attr.Value
		for _, p := range addr.Ports {
			portStrings = append(portStrings, types.StringValue(strconv.FormatInt(p, 10)))
		}
		for _, pr := range addr.PortRanges {
			if pr.Start != nil && pr.Stop != nil {
				portStrings = append(portStrings, types.StringValue(
					strconv.FormatInt(*pr.Start, 10)+"-"+strconv.FormatInt(*pr.Stop, 10),
				))
			}
		}

		ports := types.ListNull(types.StringType)
		if len(portStrings) > 0 {
			list, d := types.ListValue(types.StringType, portStrings)
			diags.Append(d...)
			ports = list
		}

		obj, d := types.ObjectValueFrom(ctx, destinationIPModel{}.AttributeTypes(), destinationIPModel{
			Address: types.StringValue(util.OrZero(addr.Address)),
			Ports:   ports,
		})
		diags.Append(d...)
		ipElements = append(ipElements, obj)
	}

	for _, ipRange := range route.IPRanges {
		obj, d := types.ObjectValueFrom(ctx, destinationIPModel{}.AttributeTypes(), destinationIPModel{
			Address: types.StringValue(util.OrZero(ipRange.Start) + "-" + util.OrZero(ipRange.Stop)),
			Ports:   types.ListNull(types.StringType),
		})
		diags.Append(d...)
		ipElements = append(ipElements, obj)
	}

	list, d := types.ListValue(elementType, ipElements)
	diags.Append(d...)
	return list
}

// trafficRouteSourceFromAPI partitions the one observed array on its own type
// discriminator: NETWORK entries become source.networks and CLIENT entries
// source.clients. ALL_CLIENTS is the default and is represented by omitting
// source entirely, so an array of nothing else reads as a null object.
func trafficRouteSourceFromAPI(
	ctx context.Context,
	diags *diag.Diagnostics,
	route *ui.TrafficRoute,
) types.Object {
	networkType := types.ObjectType{AttrTypes: sourceNetworkModel{}.AttributeTypes()}
	clientType := types.ObjectType{AttrTypes: sourceClientModel{}.AttributeTypes()}

	var networkElements []attr.Value
	var clientElements []attr.Value

	for _, td := range route.TargetDevices {
		switch util.OrZero(td.Type) {
		case "NETWORK":
			obj, d := types.ObjectValueFrom(
				ctx,
				sourceNetworkModel{}.AttributeTypes(),
				sourceNetworkModel{ID: types.StringValue(util.OrZero(td.NetworkID))},
			)
			diags.Append(d...)
			networkElements = append(networkElements, obj)
		case "CLIENT":
			obj, d := types.ObjectValueFrom(
				ctx,
				sourceClientModel{}.AttributeTypes(),
				sourceClientModel{MAC: types.StringValue(util.OrZero(td.ClientMAC))},
			)
			diags.Append(d...)
			clientElements = append(clientElements, obj)
		case trafficRouteAllClients:
			// ALL_CLIENTS is the default; represented by omitting source
		}
	}

	if len(networkElements) == 0 && len(clientElements) == 0 {
		return types.ObjectNull(sourceModel{}.AttributeTypes())
	}

	networksList := types.ListNull(networkType)
	if len(networkElements) > 0 {
		list, d := types.ListValue(networkType, networkElements)
		diags.Append(d...)
		networksList = list
	}

	clientsList := types.ListNull(clientType)
	if len(clientElements) > 0 {
		list, d := types.ListValue(clientType, clientElements)
		diags.Append(d...)
		clientsList = list
	}

	object, d := types.ObjectValueFrom(ctx, sourceModel{}.AttributeTypes(), sourceModel{
		Networks: networksList,
		Clients:  clientsList,
	})
	diags.Append(d...)
	return object
}

// trafficRoutePrefetchWANID finds the site's primary WAN network once per
// operation, deferred rather than eager: Prefetch runs on every create, read
// and update, so an eager lookup would cost a request per apply even when
// network_id is set. The closure only calls on first use.
func trafficRoutePrefetchWANID(
	client *ui.ApiClient,
) func(context.Context, string) (any, diag.Diagnostics) {
	return func(_ context.Context, site string) (any, diag.Diagnostics) {
		return func(ctx context.Context) (string, error) {
			networks, err := client.ListNetwork(ctx, site)
			if err != nil {
				return "", fmt.Errorf("unable to list networks: %w", err)
			}
			for _, n := range networks {
				if util.OrZero(n.Purpose) == ui.PurposeWAN && n.WANNetworkGroup != nil &&
					*n.WANNetworkGroup == "WAN" {
					return n.ID, nil
				}
			}
			return "", fmt.Errorf("no default WAN network found")
		}, nil
	}
}

func trafficRouteKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_traffic_route.TrafficRouteResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		IdentityVersion: 3,
	}
}

func trafficRouteKitList() resourcekit.ListSpec[ui.TrafficRoute] {
	return resourcekit.ListSpec[ui.TrafficRoute]{
		ConfigSchema: resourcekit.ListSchema("traffic routes", []string{"enabled", "matching_target", "network_id", "description"}),
		DisplayName: func(s *ui.TrafficRoute) string {
			if util.OrZero(s.Description) != "" {
				return util.OrZero(s.Description)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.TrafficRoute) string{
			"description":     func(s *ui.TrafficRoute) string { return util.OrZero(s.Description) },
			"enabled":         func(s *ui.TrafficRoute) string { return fmt.Sprintf("%t", util.OrZero(s.Enabled)) },
			"matching_target": func(s *ui.TrafficRoute) string { return util.OrZero(s.MatchingTarget) },
			"network_id":      func(s *ui.TrafficRoute) string { return util.OrZero(s.NetworkID) },
		},
	}
}

func trafficRouteKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.TrafficRoute] {
	return resourcekit.Backend[ui.TrafficRoute]{
		Read: func(ctx context.Context, site, id string) (*ui.TrafficRoute, error) {
			return client.GetTrafficRoute(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteTrafficRoute(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.TrafficRoute, error) {
			return client.ListTrafficRoute(ctx, site)
		},
		GetID: func(s *ui.TrafficRoute) string { return s.ID },
		SetID: func(s *ui.TrafficRoute, id string) { s.ID = id },
	}
}

func trafficRoutePatchBackend(client *ui.ApiClient) resourcekit.Patcher[trafficRouteKitModel, ui.TrafficRoute] {
	return resourcekit.PatchBackend[trafficRouteKitModel, ui.TrafficRoute, ui.TrafficRoutePatch]{
		Create: resourcekit.CreateFrom[trafficRouteKitModel, ui.TrafficRoute, ui.TrafficRoutePatch](client.CreateTrafficRoute),
		Patch: func(ctx context.Context, site, id string, p *ui.TrafficRoutePatch) (*ui.TrafficRoute, error) {
			if domains, _ := p.Domains.Get(); len(domains) > 0 {
				stored, err := client.GetTrafficRoute(ctx, site, id)
				if err != nil {
					return nil, err
				}
				p.Domains = ui.SetSlice(trafficRouteKeepDomainPorts(domains, stored.Domains))
			}
			return client.PatchTrafficRoute(ctx, site, id, p)
		},
	}
}

// trafficRouteKeepDomainPorts carries over the ports of each domain that
// stays: the resource has no attribute for them, and the array is replaced
// whole.
func trafficRouteKeepDomainPorts(planned, stored []ui.TrafficRouteDomains) []ui.TrafficRouteDomains {
	held := map[string]ui.TrafficRouteDomains{}
	for _, domain := range stored {
		held[util.OrZero(domain.Domain)] = domain
	}
	kept := slices.Clone(planned)
	for i, domain := range kept {
		kept[i].Ports, kept[i].PortRanges = held[util.OrZero(domain.Domain)].Ports, held[util.OrZero(domain.Domain)].PortRanges
	}
	return kept
}
