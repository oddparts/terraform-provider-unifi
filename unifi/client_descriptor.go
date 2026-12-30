package unifi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

type clientModel = clientKitModel

func clientKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Client] {
	return resourcekit.Backend[ui.Client]{
		Read: func(ctx context.Context, site, id string) (*ui.Client, error) {
			return client.GetClient(ctx, site, id)
		},
		// Delete needs the MAC but Backend.Delete only gets an id; one read
		// answers it, and the object is about to go anyway.
		Delete: func(ctx context.Context, site, id string) error {
			existing, err := client.GetClient(ctx, site, id)
			if err != nil {
				return err
			}
			return client.DeleteClientByMAC(ctx, site, util.OrZero(existing.MAC))
		},
		List: func(ctx context.Context, site string) ([]ui.Client, error) {
			return client.ListClient(ctx, site)
		},
		GetID: func(s *ui.Client) string { return s.ID },
	}
}

func clientPatchBackend(client *ui.ApiClient) resourcekit.Patcher[clientModel, ui.Client] {
	create := resourcekit.CreateFrom[clientModel, ui.Client, ui.ClientPatch](client.CreateClient)
	return resourcekit.PatchBackend[clientModel, ui.Client, ui.ClientPatch]{
		// The controller has a record of every device it has seen, and refuses
		// to create one it knows.
		Create: func(
			ctx context.Context, site string, c resourcekit.Change[clientModel], p *ui.ClientPatch,
		) (*ui.Client, error) {
			created, err := create(ctx, site, c, p)
			var refused *ui.APIError
			if !errors.As(err, &refused) || refused.Message != "api.err.MacUsed" || !c.Plan.AllowExisting.ValueBool() {
				return created, err
			}
			existing, err := client.GetClientByMAC(ctx, site, c.Plan.MAC.ValueString())
			if err != nil {
				return nil, fmt.Errorf("find the existing client: %w", err)
			}
			clientKeepUnplanned(c.Plan, p)
			return client.PatchClient(ctx, site, existing.ID, p)
		},
		Patch: client.PatchClient,
		// The controller ignores a value whose switch is off.
		Together: [][]string{
			{"fixed_ip", "use_fixedip"},
			{"fixed_ap_mac", "fixed_ap_enabled"},
			{"local_dns_record", "local_dns_record_enabled"},
			{"virtual_network_override_id", "virtual_network_override_enabled"},
		},
	}
}

// clientKeepUnplanned leaves out the switch of each value the plan does not
// set, so that taking a client over does not turn off what it has.
func clientKeepUnplanned(plan *clientModel, p *ui.ClientPatch) {
	for _, pair := range []struct {
		value attr.Value
		flag  *ui.Opt[bool]
	}{
		{plan.FixedIP, &p.UseFixedIP},
		{plan.FixedAPMAC, &p.FixedApEnabled},
		{plan.LocalDNSRecord, &p.LocalDNSRecordEnabled},
		{plan.NetworkID, &p.VirtualNetworkOverrideEnabled},
	} {
		if pair.value.IsNull() || pair.value.IsUnknown() {
			*pair.flag = ui.Opt[bool]{}
		}
	}
}

// clientGroups is what Prefetch hands the fields: the site's two group
// vocabularies, fetched fresh per operation so a renamed group can't go
// stale, and what it takes to add to them.
type clientGroups struct {
	client *ui.ApiClient
	site   string
	// mu serialises creating a missing group, or clients applied together
	// would each create one of the same name.
	mu *sync.Mutex
	// usergroups, for qos_rate.
	byID   map[string]ui.ClientGroup
	byName map[string]ui.ClientGroup
	// network-members groups, for the groups attribute.
	memberNameByID map[string]string
	memberIDByName map[string]string
}

// clientKitPrefetch reads both vocabularies and does no writes: Prefetch also
// runs on read, so a side effect here would fire on every refresh. Creating
// the usergroup a qos_rate block asks for is clientWriteQoSRate's job.
func clientKitPrefetch(client *ui.ApiClient, mu *sync.Mutex) func(context.Context, string) (any, diag.Diagnostics) {
	return func(ctx context.Context, site string) (any, diag.Diagnostics) {
		var diags diag.Diagnostics
		groups := &clientGroups{
			client: client, site: site, mu: mu,
			byID:           map[string]ui.ClientGroup{},
			byName:         map[string]ui.ClientGroup{},
			memberNameByID: map[string]string{},
			memberIDByName: map[string]string{},
		}
		userGroups, err := client.ListClientGroup(ctx, site)
		if err != nil {
			diags.AddError("Error Listing Client Groups", resourcekit.DiagErrorText(err))
			return groups, diags
		}
		for _, g := range userGroups {
			groups.byID[g.ID] = g
			groups.byName[util.OrZero(g.Name)] = g
		}
		memberGroups, err := client.ListNetworkMembersGroups(ctx, site)
		if err != nil {
			diags.AddError("Error Listing Network Members Groups", resourcekit.DiagErrorText(err))
			return groups, diags
		}
		for _, g := range memberGroups {
			groups.memberNameByID[g.ID] = util.OrZero(g.Name)
			groups.memberIDByName[util.OrZero(g.Name)] = g.ID
		}
		return groups, diags
	}
}

type clientText interface {
	attr.Value
	ValueString() string
}

// clientFlag writes the switch next to a value: the controller ignores the
// value while its switch is off, and keeps it. An update leaves alone what
// the configuration never set, or it would turn such a switch on.
func clientFlag(
	value func(*clientModel) clientText, text func(*ui.ClientPatch) *ui.Opt[string], flag func(*ui.ClientPatch) *ui.Opt[bool],
) func(context.Context, resourcekit.Change[clientModel], *ui.ClientPatch) diag.Diagnostics {
	return func(_ context.Context, c resourcekit.Change[clientModel], p *ui.ClientPatch) diag.Diagnostics {
		if c.Prior != nil && value(c.Config).IsNull() && value(c.Next).Equal(value(c.Prior)) {
			*text(p) = ui.Opt[string]{}
			return nil
		}
		*flag(p) = ui.Set(value(c.Next).ValueString() != "")
		return nil
	}
}

// clientWriteQoSRate names the usergroup a qos_rate block stands for, which
// it may have to create or re-rate first.
func clientWriteQoSRate(
	ctx context.Context, c resourcekit.Change[clientModel], p *ui.ClientPatch,
) diag.Diagnostics {
	var diags diag.Diagnostics
	// Left out of the configuration, the group stays whatever it is by now. An
	// unchanged block is not resolved: that could re-rate a group nobody changed.
	if c.Prior != nil && (c.Config.QoSRate.IsNull() || c.Next.QoSRate.Equal(c.Prior.QoSRate)) {
		return diags
	}
	// Not Next's block: it has the id of the group the client is leaving.
	block := c.Plan.QoSRate
	if block.IsUnknown() {
		block = c.Next.QoSRate
	}
	if block.IsNull() || block.IsUnknown() {
		return diags
	}
	var qos qosRateModel
	diags.Append(block.As(ctx, &qos, basetypes.ObjectAsOptions{})...)
	groups, ok := c.Prefetched.(*clientGroups)
	if !ok || diags.HasError() {
		return diags
	}
	id, d := clientResolveGroup(ctx, groups, qos)
	diags.Append(d...)
	p.UserGroupID = ui.Set(id)
	return diags
}

// clientWriteGroups turns group names into ids, creating the groups that do
// not exist.
func clientWriteGroups(
	ctx context.Context, c resourcekit.Change[clientModel], p *ui.ClientPatch,
) diag.Diagnostics {
	var diags diag.Diagnostics
	// Left out of the configuration, the groups stay whatever they are by now.
	if c.Prior != nil && (c.Config.Groups.IsNull() || c.Next.Groups.Equal(c.Prior.Groups)) {
		return diags
	}
	if c.Next.Groups.IsNull() || c.Next.Groups.IsUnknown() {
		return diags
	}
	var names []string
	diags.Append(c.Next.Groups.ElementsAs(ctx, &names, false)...)
	groups, ok := c.Prefetched.(*clientGroups)
	if !ok || diags.HasError() {
		return diags
	}
	var misses []string
	for _, name := range names {
		if _, ok := groups.memberIDByName[name]; !ok {
			misses = append(misses, name)
		}
	}
	if len(misses) > 0 {
		resolved, d := clientResolveMemberGroupsLocked(ctx, groups, misses)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		for name, id := range resolved {
			groups.memberIDByName[name], groups.memberNameByID[id] = id, name
		}
	}
	ids := make([]string, 0, len(names))
	for _, name := range names {
		ids = append(ids, groups.memberIDByName[name])
	}
	p.NetworkMembersGroupIDs = ui.SetSlice(ids)
	return diags
}

// clientResolveMemberGroupsLocked is the network-members-group miss path:
// locked for exactly this call, it re-lists to see whatever the lock's
// previous holder just created, then creates whatever of misses is still
// absent. Function-scoped so the lock releases the moment this returns
// rather than spanning the rest of the write.
func clientResolveMemberGroupsLocked(
	ctx context.Context,
	groups *clientGroups,
	misses []string,
) (map[string]string, diag.Diagnostics) {
	groups.mu.Lock()
	defer groups.mu.Unlock()

	var diags diag.Diagnostics
	list, err := groups.client.ListNetworkMembersGroups(ctx, groups.site)
	if err != nil {
		diags.AddError("Error Listing Network Members Groups",
			fmt.Sprintf("Could not list network members groups: %s", resourcekit.DiagErrorText(err)))
		return nil, diags
	}
	fresh := make(map[string]string, len(list))
	for _, g := range list {
		fresh[util.OrZero(g.Name)] = g.ID
	}

	resolved := make(map[string]string, len(misses))
	for _, name := range misses {
		if id, ok := fresh[name]; ok {
			resolved[name] = id
			continue
		}
		// A name with no network-members group behind it gets one created
		// rather than erroring; fresh is updated too so a second colliding
		// name in this same call reuses it instead of creating a duplicate.
		created, err := groups.client.CreateNetworkMembersGroup(ctx, groups.site,
			&ui.NetworkMembersGroup{Name: new(name), Members: []string{}, Type: new("CLIENTS")})
		if err != nil {
			diags.AddError("Error Creating Network Members Group",
				fmt.Sprintf("Could not create network members group %q: %s", name, resourcekit.DiagErrorText(err)))
			continue
		}
		fresh[name] = created.ID
		resolved[name] = created.ID
	}
	return resolved, diags
}

// clientReadDefaults fills what the controller leaves out: blocked for a
// client that is not, and the two attributes it never hears of, which an
// import would otherwise leave null and plan.
func clientReadDefaults(
	_ context.Context, sdk *ui.Client, _ resourcekit.Received[clientModel], model *clientModel,
) diag.Diagnostics {
	model.Blocked = types.BoolValue(sdk.Blocked != nil && *sdk.Blocked)
	if model.AllowExisting.IsNull() || model.AllowExisting.IsUnknown() {
		model.AllowExisting = types.BoolValue(defaultAllowExisting)
	}
	if model.SkipForgetOnDestroy.IsNull() || model.SkipForgetOnDestroy.IsUnknown() {
		model.SkipForgetOnDestroy = types.BoolValue(defaultSkipForgetOnDestroy)
	}
	return nil
}

// clientWithoutDisabled is client without the values whose switch is off: the
// controller keeps such a value and ignores it.
func clientWithoutDisabled(client ui.Client) ui.Client {
	for _, pair := range []struct {
		flag  *bool
		value **string
	}{
		{client.UseFixedIP, &client.FixedIP},
		{client.FixedApEnabled, &client.FixedApMAC},
		{client.LocalDNSRecordEnabled, &client.LocalDNSRecord},
		{client.VirtualNetworkOverrideEnabled, &client.VirtualNetworkOverrideID},
	} {
		if clientSwitchedOff(pair.flag) {
			*pair.value = nil
		}
	}
	return client
}

func clientSwitchedOff(flag *bool) bool { return flag != nil && !*flag }

func clientReadQoSRate(
	ctx context.Context, sdk *ui.Client, in resourcekit.Received[clientModel], model *clientModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	model.QoSRate = types.ObjectNull(qosRateModel{}.AttributeTypes())
	groups, ok := in.Prefetched.(*clientGroups)
	if !ok {
		return diags
	}
	group, found := groups.byID[util.OrZero(sdk.UserGroupID)]
	if !found {
		return diags
	}
	rate := qosRateModel{
		ID:      types.StringValue(group.ID),
		Name:    types.StringValue(util.OrZero(group.Name)),
		MaxUp:   types.Int64PointerValue(group.QOSRateMaxUp),
		MaxDown: types.Int64PointerValue(group.QOSRateMaxDown),
	}
	// An empty id or name asks for the group the rest of the block names, and
	// stays empty while the client is in it.
	var known qosRateModel
	if !in.Known.QoSRate.IsNull() && !in.Known.QoSRate.IsUnknown() {
		diags.Append(in.Known.QoSRate.As(ctx, &known, basetypes.ObjectAsOptions{})...)
	}
	if known.ID.ValueString() == group.ID || clientQoSGroupName(known) == util.OrZero(group.Name) {
		if known.ID.Equal(types.StringValue("")) {
			rate.ID = known.ID
		}
		if known.Name.Equal(types.StringValue("")) {
			rate.Name = known.Name
		}
	}
	object, d := types.ObjectValueFrom(ctx, qosRateModel{}.AttributeTypes(), rate)
	diags.Append(d...)
	model.QoSRate = object
	return diags
}

func clientReadGroups(
	ctx context.Context, sdk *ui.Client, in resourcekit.Received[clientModel], model *clientModel,
) diag.Diagnostics {
	model.Groups = types.ListNull(types.StringType)
	groups, ok := in.Prefetched.(*clientGroups)
	if !ok || len(sdk.NetworkMembersGroupIDs) == 0 {
		return nil
	}
	names := make([]string, 0, len(sdk.NetworkMembersGroupIDs))
	for _, id := range sdk.NetworkMembersGroupIDs {
		if name, found := groups.memberNameByID[id]; found {
			names = append(names, name)
			continue
		}
		// A group the site no longer lists. Reporting the id is more use than
		// dropping it silently, which would read as the client having left it.
		names = append(names, id)
	}
	// Network 11 answers with the ids in its own order, not the order
	// written. Membership is all it stores, so same members keep the
	// prior order rather than planning a reorder on every refresh.
	if clientSameGroupMembers(in.Known.Groups, names) {
		model.Groups = in.Known.Groups
		return nil
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, names)
	model.Groups = list
	return diags
}

func clientSameGroupMembers(prior types.List, names []string) bool {
	if prior.IsNull() || prior.IsUnknown() || len(prior.Elements()) != len(names) {
		return false
	}
	var held []string
	if d := prior.ElementsAs(context.Background(), &held, false); d.HasError() {
		return false
	}
	got := slices.Clone(names)
	slices.Sort(held)
	slices.Sort(got)
	return slices.Equal(held, got)
}

// clientResolveGroup turns a qos_rate block into a usergroup id, creating or
// re-rating the group when it has to. With neither id nor name given, the
// group is named after the rates themselves, so two clients asking for the
// same limits share one group instead of accumulating duplicates.
func clientResolveGroup(
	ctx context.Context,
	groups *clientGroups,
	qos qosRateModel,
) (string, diag.Diagnostics) {
	var diags diag.Diagnostics

	// ValueString() returns "" for both null and unknown, so comparing it to
	// "" already covers those states without a separate IsNull()/IsUnknown()
	// check.
	if qos.ID.ValueString() != "" {
		return qos.ID.ValueString(), diags
	}

	name := clientQoSGroupName(qos)
	if existing, found := groups.byName[name]; found {
		return clientUpdateGroupIfNeeded(ctx, groups, existing, qos)
	}

	return clientResolveGroupLocked(ctx, groups, name, qos)
}

// clientQoSGroupName is the usergroup a block without an id asks for.
func clientQoSGroupName(qos qosRateModel) string {
	if name := qos.Name.ValueString(); name != "" {
		return name
	}
	maxUp, maxDown := int64(-1), int64(-1)
	if !qos.MaxUp.IsNull() && !qos.MaxUp.IsUnknown() {
		maxUp = qos.MaxUp.ValueInt64()
	}
	if !qos.MaxDown.IsNull() && !qos.MaxDown.IsUnknown() {
		maxDown = qos.MaxDown.ValueInt64()
	}
	return fmt.Sprintf("qos-up%d-down%d", maxUp, maxDown)
}

// clientResolveGroupLocked is clientResolveGroup's miss path: locked for
// exactly this call, it re-lists to see whatever the lock's previous holder
// just created, and only creates when the miss survives the re-list.
// Function-scoped so the lock releases the moment this returns rather than
// spanning the rest of the write.
func clientResolveGroupLocked(
	ctx context.Context,
	groups *clientGroups,
	name string,
	qos qosRateModel,
) (string, diag.Diagnostics) {
	groups.mu.Lock()
	defer groups.mu.Unlock()

	var diags diag.Diagnostics
	list, err := groups.client.ListClientGroup(ctx, groups.site)
	if err != nil {
		diags.AddError("Error Listing Client Groups",
			fmt.Sprintf("Could not list client groups: %s", resourcekit.DiagErrorText(err)))
		return "", diags
	}
	for _, existing := range list {
		if util.OrZero(existing.Name) == name {
			return clientUpdateGroupIfNeeded(ctx, groups, existing, qos)
		}
	}

	created := &ui.ClientGroup{Name: new(name)}
	if !qos.MaxUp.IsNull() && !qos.MaxUp.IsUnknown() {
		v := qos.MaxUp.ValueInt64()
		created.QOSRateMaxUp = &v
	}
	if !qos.MaxDown.IsNull() && !qos.MaxDown.IsUnknown() {
		v := qos.MaxDown.ValueInt64()
		created.QOSRateMaxDown = &v
	}
	made, err := groups.client.CreateClientGroup(ctx, groups.site, created)
	if err != nil {
		diags.AddError("Error Creating Client Group",
			fmt.Sprintf("Could not create client group %q: %s", name, resourcekit.DiagErrorText(err)))
		return "", diags
	}
	groups.byID[made.ID] = *made
	return made.ID, diags
}

// clientUpdateGroupIfNeeded re-rates an existing usergroup when qos_rate's
// max_up/max_down disagree with what the controller already has, and
// returns its id unchanged otherwise.
func clientUpdateGroupIfNeeded(
	ctx context.Context,
	groups *clientGroups,
	existing ui.ClientGroup,
	qos qosRateModel,
) (string, diag.Diagnostics) {
	var diags diag.Diagnostics

	var patch ui.ClientGroupPatch
	update := false
	if !qos.MaxUp.IsNull() && !qos.MaxUp.IsUnknown() {
		desired := qos.MaxUp.ValueInt64()
		if existing.QOSRateMaxUp == nil || *existing.QOSRateMaxUp != desired {
			patch.QOSRateMaxUp = ui.Set(desired)
			update = true
		}
	}
	if !qos.MaxDown.IsNull() && !qos.MaxDown.IsUnknown() {
		desired := qos.MaxDown.ValueInt64()
		if existing.QOSRateMaxDown == nil || *existing.QOSRateMaxDown != desired {
			patch.QOSRateMaxDown = ui.Set(desired)
			update = true
		}
	}
	if update {
		updated, err := groups.client.PatchClientGroup(ctx, groups.site, existing.ID, &patch)
		if err != nil {
			diags.AddError("Error Updating Client Group",
				fmt.Sprintf("Could not update client group %q: %s", util.OrZero(existing.Name), resourcekit.DiagErrorText(err)))
			return "", diags
		}
		existing = *updated
	}
	groups.byID[existing.ID] = existing
	return existing.ID, diags
}

// clientKitSpec reads a value whose switch is off as unset: the controller
// keeps the last one.
func clientKitSpec() resourcekit.Spec[clientModel, ui.Client] {
	return resourcekit.Spec[clientModel, ui.Client]{
		Patch:    clientPatchBackend(nil),
		TypeName: "client",
		Subject:  "Client",
		ID:       func(m *clientModel) *types.String { return &m.ID },
		Site:     func(m *clientModel) *types.String { return &m.Site },
		Timeouts: func(m *clientModel) *timeouts.Value { return &m.Timeouts },
		// Fields is one literal because an instrument parses this file rather
		// than running it; a list built via a helper would be invisible to it.
		Fields: resourcekit.Override(clientGenFields(), []resourcekit.Field[clientKitModel, ui.Client]{
			resourcekit.Patched(resourcekit.StringLikeField[clientModel, ui.Client, hwtypes.MACAddress]{
				Wire:  "mac",
				Model: func(m *clientModel) *hwtypes.MACAddress { return &m.MAC },
				SDK:   func(s *ui.Client) **string { return &s.MAC },
				New: func(v basetypes.StringValue) hwtypes.MACAddress {
					return hwtypes.MACAddress{StringValue: v}
				},
			}, func(p *ui.ClientPatch) *ui.Opt[string] { return &p.MAC }),
			// The controller's to report: writing them back would undo what it
			// learned since the last refresh.
			resourcekit.ReadOnly[clientModel, ui.Client](resourcekit.StringField[clientModel, ui.Client]{
				Wire:  "hostname",
				Model: func(m *clientModel) *types.String { return &m.Hostname },
				SDK:   func(s *ui.Client) **string { return &s.Hostname },
				Elide: resourcekit.KeepZero,
			}),
			resourcekit.ReadOnly[clientModel, ui.Client](resourcekit.StringField[clientModel, ui.Client]{
				Wire:  "last_ip",
				Model: func(m *clientModel) *types.String { return &m.LastIP },
				SDK:   func(s *ui.Client) **string { return &s.LastIP },
				Elide: resourcekit.KeepZero,
			}),
			resourcekit.Extend(
				resourcekit.Patched(resourcekit.BoolPtrField[clientModel, ui.Client]{
					Wire:  "blocked",
					Model: func(m *clientModel) *types.Bool { return &m.Blocked },
					SDK:   func(s *ui.Client) **bool { return &s.Blocked },
				}, func(p *ui.ClientPatch) *ui.Opt[bool] { return &p.Blocked }),
				nil,
				clientReadDefaults),
			resourcekit.Extend(
				resourcekit.Patched(resourcekit.StringLikeField[clientModel, ui.Client, hwtypes.MACAddress]{
					Wire:  "fixed_ap_mac",
					Model: func(m *clientModel) *hwtypes.MACAddress { return &m.FixedAPMAC },
					SDK:   func(s *ui.Client) **string { return &s.FixedApMAC },
					New: func(v basetypes.StringValue) hwtypes.MACAddress {
						return hwtypes.MACAddress{StringValue: v}
					},
					Elide: resourcekit.NullZero,
				}, func(p *ui.ClientPatch) *ui.Opt[string] { return &p.FixedApMAC }),
				clientFlag(func(m *clientModel) clientText { return m.FixedAPMAC },
					func(p *ui.ClientPatch) *ui.Opt[string] { return &p.FixedApMAC },
					func(p *ui.ClientPatch) *ui.Opt[bool] { return &p.FixedApEnabled }),
				func(_ context.Context, s *ui.Client, _ resourcekit.Received[clientModel], m *clientModel) diag.Diagnostics {
					if clientSwitchedOff(s.FixedApEnabled) {
						m.FixedAPMAC = hwtypes.NewMACAddressNull()
					}
					return nil
				}),
			resourcekit.Extend(
				resourcekit.Patched(resourcekit.StringField[clientModel, ui.Client]{
					Wire:  "fixed_ip",
					Model: func(m *clientModel) *types.String { return &m.FixedIP },
					SDK:   func(s *ui.Client) **string { return &s.FixedIP },
					Elide: resourcekit.KeepZero,
				}, func(p *ui.ClientPatch) *ui.Opt[string] { return &p.FixedIP }),
				clientFlag(func(m *clientModel) clientText { return m.FixedIP },
					func(p *ui.ClientPatch) *ui.Opt[string] { return &p.FixedIP },
					func(p *ui.ClientPatch) *ui.Opt[bool] { return &p.UseFixedIP }),
				func(_ context.Context, s *ui.Client, _ resourcekit.Received[clientModel], m *clientModel) diag.Diagnostics {
					if !util.OrZero(s.UseFixedIP) {
						m.FixedIP = types.StringValue("")
					}
					return nil
				}),
			resourcekit.Extend(
				resourcekit.Patched(resourcekit.StringField[clientModel, ui.Client]{
					Wire:  "local_dns_record",
					Model: func(m *clientModel) *types.String { return &m.LocalDNSRecord },
					SDK:   func(s *ui.Client) **string { return &s.LocalDNSRecord },
					Elide: resourcekit.KeepZero,
				}, func(p *ui.ClientPatch) *ui.Opt[string] { return &p.LocalDNSRecord }),
				clientFlag(func(m *clientModel) clientText { return m.LocalDNSRecord },
					func(p *ui.ClientPatch) *ui.Opt[string] { return &p.LocalDNSRecord },
					func(p *ui.ClientPatch) *ui.Opt[bool] { return &p.LocalDNSRecordEnabled }),
				func(_ context.Context, s *ui.Client, _ resourcekit.Received[clientModel], m *clientModel) diag.Diagnostics {
					if !util.OrZero(s.LocalDNSRecordEnabled) {
						m.LocalDNSRecord = types.StringValue("")
					}
					return nil
				}),
			resourcekit.Extend(
				resourcekit.Patched(resourcekit.StringField[clientModel, ui.Client]{
					Wire:  "virtual_network_override_id",
					Model: func(m *clientModel) *types.String { return &m.NetworkID },
					SDK:   func(s *ui.Client) **string { return &s.VirtualNetworkOverrideID },
					Elide: resourcekit.KeepZero,
				}, func(p *ui.ClientPatch) *ui.Opt[string] { return &p.VirtualNetworkOverrideID }),
				clientFlag(func(m *clientModel) clientText { return m.NetworkID },
					func(p *ui.ClientPatch) *ui.Opt[string] { return &p.VirtualNetworkOverrideID },
					func(p *ui.ClientPatch) *ui.Opt[bool] { return &p.VirtualNetworkOverrideEnabled }),
				func(_ context.Context, s *ui.Client, _ resourcekit.Received[clientModel], m *clientModel) diag.Diagnostics {
					if clientSwitchedOff(s.VirtualNetworkOverrideEnabled) && !m.NetworkID.IsNull() {
						m.NetworkID = types.StringValue("")
					}
					return nil
				}),
			resourcekit.CustomField[clientModel, ui.Client, ui.ClientPatch]{
				Wires: []string{"usergroup_id"}, Write: clientWriteQoSRate, Read: clientReadQoSRate,
			},
			resourcekit.CustomField[clientModel, ui.Client, ui.ClientPatch]{
				Wires: []string{"network_members_group_ids"}, Write: clientWriteGroups, Read: clientReadGroups,
			},
		}),

		Backend: resourcekit.Backend[ui.Client]{
			// Seeded so ToModel does not nil-dereference in a test binary that
			// never calls Configure.
			GetID: func(s *ui.Client) string { return s.ID },
		},

		// A client is a record on the controller, and forgetting it is the
		// destructive act the schema makes opt-out.
		BeforeDelete: func(_ context.Context, model *clientModel) (bool, diag.Diagnostics) {
			return !model.SkipForgetOnDestroy.ValueBool(), nil
		},
	}
}
