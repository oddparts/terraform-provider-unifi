package resourcekit

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
)

// DefaultTimeout is what every operation gets when the configuration sets none.
const DefaultTimeout = 20 * time.Minute

// Backend is the SDK client's reads and its delete, reached through closures
// rather than an interface the SDK would have to satisfy. Writes are Spec.Patch.
type Backend[S any] struct {
	Read func(ctx context.Context, site, id string) (*S, error)
	// ReadByName resolves the human handle an import supplies, for the
	// surfaces whose documented import id is a name rather than the
	// controller's 24-hex id. Optional; see Spec.Name.
	ReadByName func(ctx context.Context, site, name string) (*S, error)
	Delete     func(ctx context.Context, site, id string) error
	// List is only needed by a surface that registers a list resource, which
	// is 25 of the 27. Nil on the rest.
	List func(ctx context.Context, site string) ([]S, error)

	// GetID reads the SDK struct's identity. An accessor rather than a field
	// name: a wrong one does not compile.
	GetID func(*S) string
}

// Spec is everything about one resource that varies.
type Spec[M any, S any] struct {
	// TypeName is the suffix, without the provider prefix: "dns_record".
	TypeName string
	// Subject names the resource in diagnostics: "Dns Record".
	Subject string
	Fields  []Field[M, S]
	Backend Backend[S]
	// Patch writes through the SDK's typed patches; Fields must be Patched.
	Patch Patcher[M, S]
	// IDWire is the SDK's own name for the identity field, when the mapping
	// carries it as a managed field rather than as provider_owned. It exists
	// only so the contract check can exclude it: Backend.GetID reaches the
	// identity either way, so no descriptor ever maps it as a Field.
	IDWire string

	// New builds a zero SDK struct. A generated one-liner, because Go cannot
	// instantiate S from a type parameter without a constraint that would
	// exclude the SDK's own types.
	New func() *S

	// Rehome finds an object Network 11 re-keyed away from its stored id, by
	// a key that survived the migration (a device's MAC). Read calls it only
	// for a stale id: a 24-hex id that 404s on 11.x. It returns nil, nil when
	// nothing matches, and an error when more than one does. Optional; without
	// it, a stale id is an error the practitioner resolves by re-importing.
	Rehome func(ctx context.Context, site string, prior *M) (*S, error)

	// Prefetch runs before a write or a read; every field sees its result.
	Prefetch func(ctx context.Context, site string) (any, diag.Diagnostics)
	// BeforeDelete decides whether destroying the resource destroys the object.
	// Returning false drops it from state and leaves the controller alone.
	BeforeDelete func(ctx context.Context, model *M) (bool, diag.Diagnostics)

	// MappedElsewhere names wires this Spec's own mapping.json declares
	// managed that round-trip through something other than a Fields entry on
	// this Spec. Two cases: a SIBLING document actually carries it -- an
	// Extra sharing this section's model, with its own Spec and its own SDK
	// type (usg_geo's "action" while this Spec's own SDKType is Usg) -- or
	// this Spec itself writes it through a dedicated SDK method (unifi_device's
	// "port_overrides").
	// cmd/descriptor-emitter leaves these wires out of the generated fields.
	MappedElsewhere []string

	// ID, Site and Timeouts reach the three attributes every managed surface
	// has and no policy declares as a field -- they are provider_owned in the
	// mapping, which is why they are here rather than in Fields.
	ID       func(*M) *types.String
	Site     func(*M) *types.String
	Timeouts func(*M) *timeouts.Value

	// Name opts the surface into import by name, together with
	// Backend.ReadByName. Nil means the surface imports by id alone.
	Name func(*M) *types.String

	// IDIsSite marks a site singleton, whose one object per site is
	// identified by the site itself: its Backend stamps the site as the id on
	// every object it returns, and an import handle is the site name.
	IDIsSite bool
	// ElementKeys names, per list path, the members that identify an element,
	// so a secret a read did not get follows its element. Unlisted lists keep none.
	ElementKeys map[string][]string
	// ClearedWhenEmpty lists secret paths whose SDK field is a pointer, so an
	// empty answer is a cleared secret and not a withheld one.
	ClearedWhenEmpty []string
}

// WireNames lists every SDK attribute this spec maps, in declaration order.
// It exists for the contract check that compares this against the mapping
// artifact, so a field added to the policy can't go silently unmapped.
func (s Spec[M, S]) WireNames() []string {
	names := make([]string, 0, len(s.Fields))
	for _, field := range s.Fields {
		names = append(names, fieldWireNames[M, S](field)...)
	}
	return names
}

// ToSDK renders a model as the SDK struct the controller is sent. The
// diagnostics matter: a collection field's ElementsAs conversion can report a
// type mismatch instead of panicking, and dropping that ships a half-built
// object silently.
func (s Spec[M, S]) ToSDK(ctx context.Context, model *M) (*S, diag.Diagnostics) {
	var diags diag.Diagnostics
	sdk := s.New()
	for _, field := range s.Fields {
		diags.Append(field.ToSDK(ctx, model, sdk)...)
	}
	return sdk, diags
}

// ToModel writes what the controller returned back onto the model. ID and
// Site are skipped when the Spec owns neither: a composite's section Spec has
// no id or site attribute of its own -- the composite sets those itself.
func (s Spec[M, S]) ToModel(ctx context.Context, sdk *S, model *M, site string) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, field := range s.Fields {
		diags.Append(field.ToModel(ctx, sdk, model)...)
	}
	if s.ID != nil && s.Backend.GetID != nil {
		*s.ID(model) = types.StringValue(s.Backend.GetID(sdk))
	}
	if s.Site != nil {
		*s.Site(model) = types.StringValue(site)
	}
	return diags
}

// Resource is the framework implementation every managed surface shares.
//
// Every surface must declare an identity schema: Create, Read and Update call
// resp.Identity.SetAttribute unconditionally, and one that doesn't fails at
// apply with an opaque framework error. Override IdentitySchema only if the
// surface keys on something other than id, as client does on mac.
type Resource[M any, S any] struct {
	Spec        Spec[M, S]
	DefaultSite string
	// ListSurface is the list surface, when the resource has one (see
	// list.go). Named ListSurface rather than List because list.ListResource
	// requires a method of that name, which a field called List would shadow.
	ListSurface ListSpec[S]
	// SchemaSpec is the schema, its version, and any state upgraders.
	SchemaSpec SchemaSpec
	// ControllerVersion reports the connected controller's version, or ""
	// before login. Nil means unknown, which keeps the pre-11 behaviour.
	ControllerVersion func() string

	siteOnce sync.Once
	hasSite  bool
}

// nullTimeouts is the value a listed object carries for an attribute only a
// configuration can supply. A list result has no timeouts block, and leaving
// the field at its Go zero value would put an untyped null into a typed
// object, which the framework refuses.
func nullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"read":   types.StringType,
		"update": types.StringType,
		"delete": types.StringType,
	})}
}

func (r *Resource[M, S]) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_" + r.Spec.TypeName
	resp.ResourceBehavior = Behavior()
}

// Site resolves the configured site against the provider default. An empty
// site in state means "wherever the provider points", not the empty string.
func (r *Resource[M, S]) Site(model *M) string {
	if site := r.Spec.Site(model).ValueString(); site != "" {
		return site
	}
	return r.DefaultSite
}

// requireIdentitySpec reports a Resource whose Spec omits ID, Site or
// Timeouts. A composite's section Spec may leave these nil (they belong to
// the composite instead); a whole Resource dereferences all three directly
// in Create, Read, Update, Delete and List (list.go), so a nil one here is a
// descriptor defect, not a configuration one.
func (r *Resource[M, S]) requireIdentitySpec() error {
	var missing []string
	if r.Spec.ID == nil {
		missing = append(missing, "ID")
	}
	if r.Spec.Site == nil {
		missing = append(missing, "Site")
	}
	if r.Spec.Timeouts == nil {
		missing = append(missing, "Timeouts")
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf(
		"%s declares no Spec.%s, so there is no way to serve it as a whole resource",
		r.Spec.TypeName, strings.Join(missing, "/"))
}

func (r *Resource[M, S]) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	if err := r.requireIdentitySpec(); err != nil {
		resp.Diagnostics.AddError("Error Creating "+r.Spec.Subject, DiagErrorText(err))
		return
	}
	var data M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := (*r.Spec.Timeouts(&data)).Create(ctx, DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	site := r.Site(&data)
	prefetched, prefetchDiags := r.prefetch(ctx, site)
	resp.Diagnostics.Append(prefetchDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if model := r.createPatched(ctx, req, resp, &data, site, prefetched); model != nil {
		resp.Diagnostics.Append(
			r.identify(ctx, resp.Identity, resp.State)...)
	}
}

func (r *Resource[M, S]) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	if err := r.requireIdentitySpec(); err != nil {
		resp.Diagnostics.AddError("Error Reading "+r.Spec.Subject, DiagErrorText(err))
		return
	}
	if detail, gone := r.forgetRemoved(); gone {
		resp.Diagnostics.AddWarning(NotServedSummary, detail)
		resp.State.RemoveResource(ctx)
		return
	}
	var data M
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := (*r.Spec.Timeouts(&data)).Read(ctx, DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	site := r.Site(&data)
	id := (*r.Spec.ID(&data)).ValueString()
	var found *S
	var err error
	if id == "" && r.Spec.Name != nil && r.Spec.Backend.ReadByName != nil {
		// No id means a name import landed here; a name that resolves to
		// nothing is reported as a failed import rather than a deletion.
		name := (*r.Spec.Name(&data)).ValueString()
		found, err = r.Spec.Backend.ReadByName(ctx, site, name)
		if err != nil {
			resp.Diagnostics.AddError("Error Reading "+r.Spec.Subject,
				"Could not read "+r.Spec.Subject+" with name "+name+": "+DiagErrorText(err))
			return
		}
	} else {
		found, err = r.Spec.Backend.Read(ctx, site, id)
		if err != nil {
			// A deleted resource is a state to record, not an error: removing
			// it lets the next plan recreate it.
			var notFound *ui.NotFoundError
			if errors.As(err, &notFound) {
				stale, staleDiags := r.rekeyedAway(ctx, site, id)
				resp.Diagnostics.Append(staleDiags...)
				if resp.Diagnostics.HasError() {
					return
				}
				if !stale {
					resp.State.RemoveResource(ctx)
					return
				}
				if r.Spec.Rehome != nil {
					found, err = r.Spec.Rehome(ctx, site, &data)
					if err != nil {
						resp.Diagnostics.AddError("Error Re-homing "+r.Spec.Subject,
							"Could not find "+r.Spec.Subject+" "+id+" under a Network 11 id: "+
								DiagErrorText(err))
						return
					}
				}
				if found == nil {
					resp.Diagnostics.AddError(StaleIDSummary,
						staleIDDetail(r.Spec.Subject, site, id))
					return
				}
			} else {
				resp.Diagnostics.AddError("Error Reading "+r.Spec.Subject,
					"Could not read "+r.Spec.Subject+" with ID "+id+": "+DiagErrorText(err))
				return
			}
		}
	}
	prefetched, prefetchDiags := r.prefetch(ctx, site)
	resp.Diagnostics.Append(prefetchDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// prior is the state here -- what the last apply recorded.
	prior := data
	resp.Diagnostics.Append(
		r.receive(ctx, found, &data, site,
			Received[M]{Known: prior, Imported: justImported(req.State.Raw), Prefetched: prefetched})...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A stored identity stands, unless the id itself moved: Network 11 re-keys
	// objects, and a GET by the old id can answer under the new one.
	if !HasStoredIdentity(req.Identity) ||
		(*r.Spec.ID(&prior)).ValueString() != (*r.Spec.ID(&data)).ValueString() {
		resp.Diagnostics.Append(r.identify(ctx, resp.Identity, resp.State)...)
	}
	resp.Diagnostics.Append(keepWithheldSecrets(
		ctx, req.State, &resp.State, r.Spec.ElementKeys, r.Spec.ClearedWhenEmpty, r.Spec.readsWithheld())...)
}

// HasStoredIdentity reports whether Read was handed an identity it must return
// unchanged. The framework rejects any change to one on refresh, and the
// response identity already starts as a copy of it, so Read only writes an
// identity when none was stored -- state from before identity support, or an
// import that routed by name.
func HasStoredIdentity(identity *tfsdk.ResourceIdentity) bool {
	return identity != nil && !identity.Raw.IsFullyNull()
}

func (r *Resource[M, S]) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	if err := r.requireIdentitySpec(); err != nil {
		resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject, DiagErrorText(err))
		return
	}
	var state, plan M
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := (*r.Spec.Timeouts(&plan)).Update(ctx, DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if model := r.updatePatched(ctx, req, resp, &state, &plan); model != nil {
		resp.Diagnostics.Append(
			r.identify(ctx, resp.Identity, resp.State)...)
	}
}

func (r *Resource[M, S]) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	if err := r.requireIdentitySpec(); err != nil {
		resp.Diagnostics.AddError("Error Deleting "+r.Spec.Subject, DiagErrorText(err))
		return
	}
	// Reached with -refresh=false; a refresh has already let the state go.
	if detail, gone := r.forgetRemoved(); gone {
		resp.Diagnostics.AddWarning(NotServedSummary, detail)
		return
	}
	var data M
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := (*r.Spec.Timeouts(&data)).Delete(ctx, DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// A not-found delete succeeds on every resource the kit serves: delete's
	// goal state is already reached when the object is absent, and erroring
	// there leaves state Terraform won't release.
	if r.Spec.BeforeDelete != nil {
		proceed, deleteDiags := r.Spec.BeforeDelete(ctx, &data)
		resp.Diagnostics.Append(deleteDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if !proceed {
			return
		}
	}

	if err := r.Spec.Backend.Delete(
		ctx,
		r.Site(&data),
		(*r.Spec.ID(&data)).ValueString(),
	); err != nil {
		var notFound *ui.NotFoundError
		if errors.As(err, &notFound) {
			return
		}
		resp.Diagnostics.AddError("Error Deleting "+r.Spec.Subject, DiagErrorText(err))
		return
	}
}

// ImportState accepts "site:id" or "id", or for a site singleton
// (Spec.IDIsSite) the site name alone.
//
// The form is the provider's, not the resource's: every managed surface is
// scoped by site and identified by an opaque controller id, so this is one
// implementation rather than twenty-seven identical ones.
func (r *Resource[M, S]) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	if detail := r.removed(); detail != "" {
		resp.Diagnostics.AddError(NotServedSummary, detail)
		return
	}
	handle := req.ID
	if handle == "" && req.Identity != nil {
		// An import block's identity = {...} (Terraform 1.12+) leaves req.ID
		// empty; core hands the handle over via req.Identity instead.
		var identityID types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &identityID)...)
		if resp.Diagnostics.HasError() {
			return
		}
		handle = identityID.ValueString()
	}
	if HasStoredIdentity(req.Identity) && r.scoped(ctx) {
		var site types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("site"), &site)...)
		if site.ValueString() != "" {
			resp.Diagnostics.Append(r.importSite(ctx, site.ValueString(), resp)...)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if r.Spec.IDIsSite {
		if handle == "" || strings.Contains(handle, ":") {
			resp.Diagnostics.AddError("Invalid Import ID",
				"Import ID must be the site name: "+r.Spec.Subject+
					" is one object per site, identified by the site alone")
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("site"), handle)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), handle)...)
		if resp.Identity != nil {
			resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), handle)...)
		}
		return
	}
	parts := strings.Split(handle, ":")
	switch len(parts) {
	case 2:
		resp.Diagnostics.Append(r.importSite(ctx, parts[0], resp)...)
		handle = parts[1]
	case 1:
	default:
		resp.Diagnostics.AddError("Invalid Import ID",
			"Import ID must be in format 'site:id' or 'id'")
		return
	}

	// A surface with a name lookup accepts a human handle: an explicit
	// "name=" prefix, or anything that isn't a controller id (24-hex, or a
	// UUID from Network 11 on).
	if r.Spec.Name != nil && r.Spec.Backend.ReadByName != nil {
		if name, ok := strings.CutPrefix(handle, "name="); ok {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
			return
		}
		if !controllerID.MatchString(handle) && !controllerUUID.MatchString(handle) {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), handle)...)
			return
		}
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), handle)...)
	// Identity is set here too, not only in Read: the framework pre-populates
	// the post-import read's identity from this response, and leaving it null
	// turns a clean not-found into "Missing Resource Identity After Read"
	// instead of the normal not-found message.
	if resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), handle)...)
	}
}

func (r *Resource[M, S]) importSite(ctx context.Context, site string, resp *resource.ImportStateResponse) diag.Diagnostics {
	diags := resp.State.SetAttribute(ctx, path.Root("site"), site)
	if resp.Identity != nil && r.scoped(ctx) {
		diags.Append(resp.Identity.SetAttribute(ctx, path.Root("site"), site)...)
	}
	return diags
}

// controllerID is the shape of every controller-assigned object id. A handle
// that does not match it cannot be one, which is what lets a bare name be
// told apart from an id without asking anyone.
var controllerID = regexp.MustCompile(`^[0-9a-f]{24}$`)

// prefetch reads whatever the resource needs beyond its own object, or nothing.
func (r *Resource[M, S]) prefetch(ctx context.Context, site string) (any, diag.Diagnostics) {
	if r.Spec.Prefetch == nil {
		return nil, nil
	}
	return r.Spec.Prefetch(ctx, site)
}

// SchemaSpec is the schema half of a resource, all of it generated or declared.
type SchemaSpec struct {
	// Resource is the generated schema for this surface. Passed
	// rather than derived: the generated function is named per package and the
	// kit cannot reach it generically.
	Resource func(context.Context) schema.Schema

	// Version is the schema version this resource serves. Getting it wrong
	// doesn't error -- Terraform just skips the upgrader silently, and state
	// stays in the old shape forever.
	Version int64

	// Timeouts says which operations accept a timeout. Every managed surface in
	// this provider accepts all four.
	Timeouts timeouts.Opts

	// Upgraders migrate prior state, keyed by the version being upgraded FROM.
	// Genuinely per-resource: what changed between two versions of one schema
	// is not derivable from either. A version without one is read as it fits.
	Upgraders func(context.Context, schema.Schema) map[int64]resource.StateUpgrader

	// Rewrite moves values another shape keeps under different names, for the
	// versions Upgraders leaves out.
	Rewrite func(map[string]any)

	// IdentityVersion is the last identity schema version without a site. A
	// resource with a site attribute serves one more.
	IdentityVersion int64
}

func (r *Resource[M, S]) Schema(
	ctx context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = r.SchemaSpec.Resource(ctx)
	resp.Schema.Version = r.SchemaSpec.Version
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(ctx, r.SchemaSpec.Timeouts)
}

// IdentitySchema is the controller's opaque id, required for import, and the
// site the object lives in, if it lives in one.
func (r *Resource[M, S]) IdentitySchema(
	ctx context.Context,
	_ resource.IdentitySchemaRequest,
	resp *resource.IdentitySchemaResponse,
) {
	resp.IdentitySchema = identityschema.Schema{
		Version: r.SchemaSpec.IdentityVersion,
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{RequiredForImport: true},
		},
	}
	if r.scoped(ctx) {
		resp.IdentitySchema.Version++
		resp.IdentitySchema.Attributes["site"] = identityschema.StringAttribute{OptionalForImport: true}
	}
}

// scoped reports a resource that has a site attribute.
func (r *Resource[M, S]) scoped(ctx context.Context) bool {
	if r.SchemaSpec.Resource == nil {
		return false
	}
	r.siteOnce.Do(func() {
		_, r.hasSite = r.SchemaSpec.Resource(ctx).Attributes["site"]
	})
	return r.hasSite
}

type attributes interface {
	GetAttribute(ctx context.Context, at path.Path, target any) diag.Diagnostics
}

// identify copies the identity attributes out of what was read.
func (r *Resource[M, S]) identify(ctx context.Context, identity *tfsdk.ResourceIdentity, from attributes) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, name := range []string{"id", "site"} {
		if name == "site" && !r.scoped(ctx) {
			break
		}
		var value types.String
		diags.Append(from.GetAttribute(ctx, path.Root(name), &value)...)
		diags.Append(identity.SetAttribute(ctx, path.Root(name), value)...)
	}
	return diags
}

func (r *Resource[M, S]) UpgradeIdentity(context.Context) map[int64]resource.IdentityUpgrader {
	return IdentityUpgraders(r.SchemaSpec.IdentityVersion + 1)
}

// UpgradeState hands the upgraders the schema they are migrating TO, which is
// the one thing they all need and none of them can build.
func (r *Resource[M, S]) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	var built resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &built)
	var own map[int64]resource.StateUpgrader
	if r.SchemaSpec.Upgraders != nil {
		own = r.SchemaSpec.Upgraders(ctx, built.Schema)
	}
	return StateUpgraders(ctx, built.Schema, own, r.SchemaSpec.Rewrite)
}

// controllerUUID is the id shape Network 11 re-keys objects to.
var controllerUUID = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// rekeyedAway reports whether a not-found id may only have been re-keyed:
// Network 11 replaces 24-hex ids with UUIDs, and on some collections the old
// id stops resolving. Dropping such a resource makes the next apply create a
// duplicate of an object that still exists.
//
// The version is best-effort: a UniFi OS console reports none in status, and
// the SDK's sysinfo fallback swallows its own errors. When it is unknown, the
// collection itself answers: any UUID id means Network 11. A listing that
// fails keeps the state, since dropping on a guess is what this prevents.
func (r *Resource[M, S]) rekeyedAway(ctx context.Context, site, id string) (bool, diag.Diagnostics) {
	if !controllerID.MatchString(id) {
		return false, nil
	}
	version := ""
	if r.ControllerVersion != nil {
		version = r.ControllerVersion()
	}
	if major := controllerMajor(version); major >= 11 {
		return true, nil
	} else if major > 0 {
		return false, nil
	}
	var diags diag.Diagnostics
	if r.Spec.Backend.List == nil {
		diags.AddWarning("Controller Version Unknown",
			fmt.Sprintf("The controller reported no version (%q), so the provider cannot "+
				"tell whether %s %q in site %q was deleted or re-keyed by Network 11. "+
				"Treating it as deleted.", version, r.Spec.Subject, id, site))
		return false, diags
	}
	objects, err := r.Spec.Backend.List(ctx, site)
	if err != nil {
		diags.AddError("Error Reading "+r.Spec.Subject,
			fmt.Sprintf("%s %q was not found in site %q, and the controller reported no "+
				"version. Listing the collection to tell a deletion from a Network 11 "+
				"re-key also failed, so the state is kept: %s",
				r.Spec.Subject, id, site, DiagErrorText(err)))
		return false, diags
	}
	for i := range objects {
		if controllerUUID.MatchString(r.Spec.Backend.GetID(&objects[i])) {
			return true, nil
		}
	}
	diags.AddWarning("Controller Version Unknown",
		fmt.Sprintf("The controller reported no version (%q). No %s in site %q has a "+
			"Network 11 id, so %q is treated as deleted.", version, r.Spec.Subject, site, id))
	return false, diags
}

// controllerMajor is the leading number of a version string, or 0 when there
// is none to read.
func controllerMajor(version string) int {
	head, _, _ := strings.Cut(version, ".")
	major, err := strconv.Atoi(head)
	if err != nil {
		return 0
	}
	return major
}

func staleIDDetail(subject, site, id string) string {
	return fmt.Sprintf("The controller is on Network 11 or later and has no %s with the "+
		"pre-11 id %q in site %q. Network 11 re-keys objects with UUIDs, so the object "+
		"probably still exists under a new id. Removing it from state would make the "+
		"next apply create a duplicate, so the provider stops here instead.\n\n"+
		"To recover, find the object's new id on the controller, then either:\n"+
		"  - terraform state rm <address>, then import it again with the new id "+
		"(terraform import <address> %s:<new-id>, or an import block); or\n"+
		"  - terraform state rm <address> alone, if the object really was deleted "+
		"and the next apply should create it.",
		subject, id, site, site)
}

// Behavior is what every kit surface declares in Metadata. The identity is
// mutable because Network 11 re-keys objects: a GET by a network's old id
// answers with the object under its new UUID, and Read moves the identity
// along with the id.
func Behavior() resource.ResourceBehavior {
	return resource.ResourceBehavior{MutableIdentity: true}
}

// StaleIDSummary is the summary of the error Read raises for a pre-11 id that
// Network 11 re-keyed away. ubitofu's rekey command matches on this exact
// string, so changing it breaks that tool silently.
const StaleIDSummary = "Stale Pre-Network-11 ID"

// ControllerMajor is the leading number of a controller version, or 0 when
// the version is unknown, for hooks whose behaviour changes with Network 11.
func ControllerMajor(version string) int { return controllerMajor(version) }
