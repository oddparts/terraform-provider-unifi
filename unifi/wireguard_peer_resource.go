package unifi

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// wireguardPeerKitResource is the one parent-scoped surface: every SDK call
// for a peer names the WireGuard server network it lives under, but the kit's
// closures only receive (site, id). This wrapper takes network_id from the
// plan or state and rebinds the backend before delegating, and List decodes
// its own scoped config (as client's does).
type wireguardPeerKitResource struct {
	resourcekit.Resource[wireguardPeerKitModel, ui.WireGuardPeer]

	// scopedBackend builds the backend for one parent network. A factory
	// rather than a client field, so the overrides' rebinding stays
	// injectable: a test can hand in a factory returning a fake and still
	// see exactly which network the resource asked for.
	scopedBackend func(networkID string) resourcekit.Backend[ui.WireGuardPeer]
}

var (
	_ resource.Resource                = &wireguardPeerKitResource{}
	_ resource.ResourceWithImportState = &wireguardPeerKitResource{}
	_ resource.ResourceWithIdentity    = &wireguardPeerKitResource{}
	_ list.ListResource                = &wireguardPeerKitResource{}
	_ list.ListResourceWithConfigure   = &wireguardPeerKitResource{}
)

func newWireguardPeerKitResource() *wireguardPeerKitResource {
	r := &wireguardPeerKitResource{}
	r.Spec = wireguardPeerKitSpec()
	r.SchemaSpec = wireguardPeerKitSchema()
	r.ListSurface = wireguardPeerKitList()
	return r
}

func NewWireguardPeerResource() resource.Resource { return newWireguardPeerKitResource() }

func NewWireguardPeerListResource() list.ListResource { return newWireguardPeerKitResource() }

// IdentitySchema adds the parent network, without which a peer has no address.
func (r *wireguardPeerKitResource) IdentitySchema(
	ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse,
) {
	r.Resource.IdentitySchema(ctx, req, resp)
	resp.IdentitySchema.Attributes["network_id"] = identityschema.StringAttribute{RequiredForImport: true}
}

// identify completes the identity from the state, also one stored by a version
// that kept only the id.
func (r *wireguardPeerKitResource) identify(
	ctx context.Context, state tfsdk.State, identity *tfsdk.ResourceIdentity,
) (diags diag.Diagnostics) {
	if identity == nil || state.Raw.IsNull() {
		return nil
	}
	for _, name := range []string{"network_id", "site"} {
		var value types.String
		diags.Append(state.GetAttribute(ctx, path.Root(name), &value)...)
		diags.Append(identity.SetAttribute(ctx, path.Root(name), value)...)
	}
	return diags
}

func (r *wireguardPeerKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.scopedBackend = func(networkID string) resourcekit.Backend[ui.WireGuardPeer] {
		return wireguardPeerKitBackend(client.ApiClient, networkID)
	}
	// Bound without a parent network; each operation rebinds with the real one.
	r.Spec.Backend = r.scopedBackend("")
	r.Spec.Patch = wireguardPeerPatchBackend(client.ApiClient)
	r.Spec.Rehome = wireguardPeerRehome(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

// Create binds the network the plan names, for the read that checks the write.
func (r *wireguardPeerKitResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var networkID types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("network_id"), &networkID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.Spec.Backend = r.scopedBackend(networkID.ValueString())
	r.Resource.Create(ctx, req, resp)
	resp.Diagnostics.Append(r.identify(ctx, resp.State, resp.Identity)...)
}

// Update binds the same way Create does.
func (r *wireguardPeerKitResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var networkID types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("network_id"), &networkID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.Spec.Backend = r.scopedBackend(networkID.ValueString())
	r.Resource.Update(ctx, req, resp)
	resp.Diagnostics.Append(r.identify(ctx, resp.State, resp.Identity)...)
}

// Read rebinds the backend to the network the peer belongs to, then runs the
// kit's Read. network_id is Required and RequiresReplace, so state always
// holds it -- an import supplies it through the import handle.
func (r *wireguardPeerKitResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var networkID types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("network_id"), &networkID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.Spec.Backend = r.scopedBackend(networkID.ValueString())
	r.Resource.Read(ctx, req, resp)
	resp.Diagnostics.Append(r.identify(ctx, resp.State, resp.Identity)...)
}

// Delete rebinds the same way Read does.
func (r *wireguardPeerKitResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var networkID types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("network_id"), &networkID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.Spec.Backend = r.scopedBackend(networkID.ValueString())
	r.Resource.Delete(ctx, req, resp)
}

// ImportState accepts "site:network_id:id" or "network_id:id" for the
// default site: the parent network is part of a peer's address, so the
// kit's uniform "site:id" form cannot name one. An identity names the same
// three.
func (r *wireguardPeerKitResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	var site, networkID, id types.String
	idParts := strings.Split(req.ID, ":")
	switch {
	case req.ID == "" && req.Identity != nil:
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("site"), &site)...)
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("network_id"), &networkID)...)
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &id)...)
	case len(idParts) == 3:
		site, networkID, id = types.StringValue(idParts[0]), types.StringValue(idParts[1]), types.StringValue(idParts[2])
	case len(idParts) == 2:
		networkID, id = types.StringValue(idParts[0]), types.StringValue(idParts[1])
	default:
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			"Import ID must be in format 'site:network_id:id' or 'network_id:id'",
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("site"), site)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("network_id"), networkID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	// Identity is set here too, not only in Read: the framework pre-populates
	// the post-import read's identity from this response, and leaving it null
	// turns a clean not-found into "Missing Resource Identity After Read".
	if resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), id)...)
		resp.Diagnostics.Append(r.identify(ctx, resp.State, resp.Identity)...)
	}
}

// wireguardPeerListConfigModel is resourcekit.ListConfig plus the parent
// network: peers can only be listed within a WireGuard server network, so
// `network_id` is required.
type wireguardPeerListConfigModel struct {
	Site      types.String `tfsdk:"site"`
	NetworkID types.String `tfsdk:"network_id"`
	Filter    types.List   `tfsdk:"filter"`
}

// List implements [list.ListResource]. The kit's List decodes the uniform
// two-attribute config, which this surface's network_id does not fit, so the
// walk lives here -- same shape, scoped fetch.
func (r *wireguardPeerKitResource) List(
	ctx context.Context,
	req list.ListRequest,
	stream *list.ListResultsStream,
) {
	var config wireguardPeerListConfigModel
	if diags := req.Config.Get(ctx, &config); diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}

	site := config.Site.ValueString()
	if site == "" {
		site = r.DefaultSite
	}

	wanted := map[string]string{}
	if !config.Filter.IsNull() && !config.Filter.IsUnknown() {
		var filters []resourcekit.ListFilter
		if diags := config.Filter.ElementsAs(ctx, &filters, false); diags.HasError() {
			stream.Results = list.ListResultsStreamDiagnostics(diags)
			return
		}
		for _, f := range filters {
			wanted[f.Name.ValueString()] = f.Value.ValueString()
		}
	}

	// The same refusal the kit's List makes: a filter naming no field would
	// otherwise match everything, which reads as "nothing matched" rather
	// than as the practitioner's mistake.
	var unknown diag.Diagnostics
	for name := range wanted {
		if name != "name" {
			unknown.AddError("Unknown filter",
				"This resource has no filterable field named "+name+
					". A filter that names nothing would match everything.")
		}
	}
	if unknown.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(unknown)
		return
	}

	peers, err := r.scopedBackend(config.NetworkID.ValueString()).List(ctx, site)
	if err != nil {
		var d diag.Diagnostics
		d.AddError("Error Listing WireGuard Peers", resourcekit.DiagErrorText(err))
		stream.Results = list.ListResultsStreamDiagnostics(d)
		return
	}

	stream.Results = func(push func(list.ListResult) bool) {
		for i := range peers {
			peer := &peers[i]
			if value, ok := wanted["name"]; ok && util.OrZero(peer.Name) != value {
				continue
			}

			result := req.NewListResult(ctx)
			if util.OrZero(peer.Name) != "" {
				result.DisplayName = util.OrZero(peer.Name)
			} else {
				result.DisplayName = peer.ID
			}
			result.Diagnostics.Append(result.Identity.SetAttribute(
				ctx, path.Root("id"), types.StringValue(peer.ID))...)

			var model wireguardPeerKitModel
			result.Diagnostics.Append(r.Spec.ToModel(ctx, peer, &model, site)...)
			model.Timeouts = timeoutsNullValue()
			result.Diagnostics.Append(result.Resource.Set(ctx, model)...)
			result.Diagnostics.Append(result.Identity.SetAttribute(ctx, path.Root("network_id"), config.NetworkID)...)
			result.Diagnostics.Append(result.Identity.SetAttribute(ctx, path.Root("site"), site)...)

			if !push(result) {
				return
			}
		}
	}
}
