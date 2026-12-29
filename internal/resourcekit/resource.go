package resourcekit

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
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

// Backend is the SDK client, reached through closures rather than an interface
// the SDK would have to satisfy.
type Backend[S any] struct {
	// Create POSTs a whole new object. A surface that adopts an existing one
	// (unifi_device) must use CreateFields instead, or an unset plan field
	// gets asserted to zero over the object's live config.
	Create func(ctx context.Context, site string, in *S) (*S, error)
	// CreateFields is the field-masked create, for a surface whose "create" is
	// a PATCH of an object the controller already holds (unifi_device, or a
	// site singleton). Exactly one of Create and CreateFields must be set. A
	// plan that sets nothing reads the object instead of patching it.
	CreateFields func(ctx context.Context, site string, in *S, fields ...string) (*S, error)
	Read         func(ctx context.Context, site, id string) (*S, error)
	// ReadByName resolves the human handle an import supplies, for the
	// surfaces whose documented import id is a name rather than the
	// controller's 24-hex id. Optional; see Spec.Name.
	ReadByName   func(ctx context.Context, site, name string) (*S, error)
	UpdateFields func(ctx context.Context, site string, in *S, fields ...string) (*S, error)
	Delete       func(ctx context.Context, site, id string) error
	// List is only needed by a surface that registers a list resource, which
	// is 25 of the 27. Nil on the rest.
	List func(ctx context.Context, site string) ([]S, error)

	// ID reads and writes the SDK struct's identity. Separate accessors rather
	// than a field name, for the same reason as everything else here: a wrong
	// one does not compile.
	GetID func(*S) string
	SetID func(*S, string)
}

// Spec is everything about one resource that varies.
type Spec[M any, S any] struct {
	// TypeName is the suffix, without the provider prefix: "dns_record".
	TypeName string
	// Subject names the resource in diagnostics: "Dns Record".
	Subject string
	Fields  []Field[M, S]
	Backend Backend[S]
	// Patch writes through the SDK's typed patches. Set, it replaces
	// Backend's Create, CreateFields and UpdateFields, every hook but
	// Prefetch and BeforeDelete, and the wire lists; Fields must be Patched.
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

	// Prefetch runs before the object is built and its result is handed to both
	// other hooks. BeforeSend may mutate the SDK object; AfterReceive may write
	// model attributes the field list does not cover.
	Prefetch func(ctx context.Context, site string) (any, diag.Diagnostics)
	// BeforeSend: config is what the practitioner wrote (null where omitted);
	// effective is what the object was built from (plan on create, state with
	// plan applied on update). Derive values from effective, not the plan, or
	// an unrelated apply can silently re-derive a value the practitioner pinned.
	// prior mirrors AfterReceive's own prior parameter: the state as it stood
	// before this apply touched it, still unmerged with the plan (the zero
	// model on create, since there is no prior state then). effective has
	// already had the plan applied by the time BeforeSend runs, so prior is
	// the only parameter that can still answer "what did the controller hold
	// before this write" -- a mapper that needs to clear something the plan
	// dropped has nowhere else to learn what to clear.
	BeforeSend func(ctx context.Context, config, effective *M, prior M, sdk *S, prefetched any) diag.Diagnostics
	// AfterReceive's model has already been overwritten by ToModel for every
	// Field-decoded attribute; prior is the plan on create, the state on read,
	// and the state with the plan applied on update. An attribute no Field
	// touches keeps its prior value in model instead (e.g. device's
	// port_override). A list hands a zero prior, since nothing was recorded.
	AfterReceive func(ctx context.Context, sdk *S, model *M, prior M, prefetched any) diag.Diagnostics

	// BeforeDelete decides whether destroying the resource destroys the object.
	// Returning false drops it from state and leaves the controller alone.
	BeforeDelete func(ctx context.Context, model *M) (bool, diag.Diagnostics)

	// UnwritableWires reports wire names this object's encoder will not emit,
	// so the mask can drop them instead of the write being refused: go-unifi
	// hard-errors on a masked name that's absent and never emitted, but sends
	// zero for one that's absent yet the encoder would otherwise emit it --
	// only the former should be reported here.
	UnwritableWires func(sdk *S) []string

	// AlwaysWire names wire fields that BeforeSend sets, so they join the
	// update mask even when the plan doesn't mention them. Only for
	// hook-derived values; a practitioner-set field belongs in Fields.
	AlwaysWire []string

	// MappedElsewhere names wires this Spec's own mapping.json declares
	// managed that round-trip through something other than a Fields entry on
	// this Spec. Two cases: a SIBLING document actually carries it -- an
	// Extra sharing this section's model, with its own Spec and its own SDK
	// type (usg_geo's "action" while this Spec's own SDKType is Usg) -- or
	// this Spec itself writes it through a dedicated SDK method instead of
	// the general masked write (unifi_device's "port_overrides", through
	// UpdateDevicePortOverrides rather than UpdateDeviceFields, because the
	// general masked write's whole-array replace can silently clobber a port
	// the caller never declared -- see writeDeclaredPortOverrides).
	// It exists only so TestEveryDescriptorAgreesWithItsSources can treat
	// them as accounted for without checking them against THIS Spec's SDK
	// struct, which would be the wrong struct to ask for the sibling case;
	// unlike AlwaysWire it never joins the wire mask and WireNameProblems
	// does not validate it against this Spec's own SDK tags. Whichever code
	// path actually performs the write is what proves these wires
	// round-trip -- this field only silences a false positive here.
	MappedElsewhere []string

	// HookOwned names model attributes an AfterReceive hook is the sole
	// authority for. copyUncoveredPlanValues must leave these to the hook: the
	// value the hook reconciled from the controller's answer would otherwise be
	// overwritten by the raw plan on every create and update (on a pure Read
	// there is no ApplyPlanToState, so the reconcile survives regardless).
	// Each accessor returns a POINTER to the attribute -- exactly what ID and
	// Site return -- so its address joins the covered set the same way theirs
	// do. unifi_device's port_override is the case this exists for: it is not a
	// Field (it round-trips through UpdateDevicePortOverrides, see
	// MappedElsewhere) yet deviceReconcilePortOverrides rebuilds it from the
	// response, and without this the plan copy would clobber that reconcile.
	HookOwned []func(*M) any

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

// maskFields is the field-mask computation WireFields and specSection both
// need. WireFields refuses an empty result -- a whole resource's masked
// update naming no field is a no-op, indistinguishable from success. A
// section's masked write treats the same empty result as a legitimate
// no-op instead (a configured-but-empty section object writes nothing), so
// it calls this directly rather than through WireFields' refusal.
func (s Spec[M, S]) maskFields(plan *M) ([]string, error) {
	fields := make([]string, 0, len(s.Fields))
	seen := make(map[string]struct{}, len(s.Fields))
	for _, field := range s.Fields {
		if !field.SetInPlan(plan) {
			continue
		}
		// Every name the field WILL write, not every name it can: a scattered
		// object masking a wire its Encode left alone would send that wire's
		// zero and clear the controller's value. See
		// ScatteredObjectField.ConditionalWires.
		for _, name := range fieldMaskWireNames[M, S](field, plan) {
			if _, duplicate := seen[name]; duplicate {
				return nil, fmt.Errorf("%s patch names %q twice", s.TypeName, name)
			}
			seen[name] = struct{}{}
			fields = append(fields, name)
		}
	}
	// Fields a hook derives join the mask unconditionally, since nothing in
	// the plan can put them there.
	for _, name := range s.AlwaysWire {
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		fields = append(fields, name)
	}
	return fields, nil
}

// WireFields lists the SDK names of every attribute the plan set, for a
// masked update. An empty result errors rather than sending nothing: a
// masked update naming no field is a no-op patch, indistinguishable from
// success while changing nothing the plan asked for.
func (s Spec[M, S]) WireFields(plan *M) ([]string, error) {
	fields, err := s.maskFields(plan)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("%s patch needs at least one managed field", s.TypeName)
	}
	return fields, nil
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

// ApplyPlanToState moves the plan's set values onto the state, leaving the rest.
func (s Spec[M, S]) ApplyPlanToState(plan, state *M) {
	s.applyOwnFieldsToState(plan, state)
	s.copyUncoveredPlanValues(plan, state)
}

// applyOwnFieldsToState runs CopyPlanToState for exactly this spec's own
// Fields, with no catch-all for the rest of M. It is what SpecDocument.Write
// uses instead of ApplyPlanToState: an Extra's Fields cover only a slice of
// the section model it shares with the primary and any sibling Extras, so
// copyUncoveredPlanValues' "no Field claims this" premise is false for
// everything outside that slice -- applied from an Extra, it would treat the
// primary's own attributes as uncovered and overwrite whatever the primary's
// (possibly merge-aware, e.g. ObjectField's) CopyPlanToState just produced
// with a wholesale plan copy, unknown members included.
func (s Spec[M, S]) applyOwnFieldsToState(plan, state *M) {
	for _, field := range s.Fields {
		field.CopyPlanToState(plan, state)
	}
}

// copyHookOwnedPlanValues moves the plan's known value for each
// HookOwned attribute into state. ApplyPlanToState skips these so the plan
// cannot overwrite what the hook reconciled from the controller's answer --
// right after the write. Before the write the hook has not run, and its prior
// is this state: left at the old value, a hook that rebuilds its attribute
// from prior has the wrong template. unifi_device's radio_table is the case:
// declared on a device whose state held none (any import), the hook saw a null
// prior, kept it null, and the apply failed as an inconsistent result even
// though the radios were written.
func (s Spec[M, S]) copyHookOwnedPlanValues(plan, state *M) {
	for _, accessor := range s.HookOwned {
		dst := reflect.ValueOf(accessor(state))
		src := reflect.ValueOf(accessor(plan))
		if dst.Kind() != reflect.Ptr || src.Kind() != reflect.Ptr {
			continue
		}
		value, ok := src.Elem().Interface().(attr.Value)
		if !ok || value.IsUnknown() {
			continue
		}
		dst.Elem().Set(src.Elem())
	}
}

// copyUncoveredPlanValues moves every set plan value no Field claims -- needed
// because a hook-derived attribute (e.g. network's vlan) has no Field to carry
// the plan's change forward. A known, non-null plan value wins; null and
// unknown are left alone, matching CopyPlanToState's own rule.
func (s Spec[M, S]) copyUncoveredPlanValues(plan, state *M) {
	covered := map[uintptr]struct{}{}
	// The kit-owned attributes are not the plan's to assert: the id is the
	// controller's answer, and site and timeouts have their own handling.
	if s.ID != nil {
		covered[reflect.ValueOf(s.ID(state)).Pointer()] = struct{}{}
	}
	if s.Site != nil {
		covered[reflect.ValueOf(s.Site(state)).Pointer()] = struct{}{}
	}
	if s.Timeouts != nil {
		covered[reflect.ValueOf(s.Timeouts(state)).Pointer()] = struct{}{}
	}
	// An attribute a hook reconciles is not the plan's to overwrite either --
	// the accessor hands back a pointer to it, the same shape ID/Site/Timeouts
	// use above.
	for _, accessor := range s.HookOwned {
		ptr := reflect.ValueOf(accessor(state))
		if ptr.Kind() == reflect.Ptr {
			covered[ptr.Pointer()] = struct{}{}
		}
	}
	for _, field := range s.Fields {
		if wrapper, ok := field.(interface{ Unwrap() Field[M, S] }); ok {
			field = wrapper.Unwrap()
		}
		accessor := reflect.ValueOf(field).FieldByName("Model")
		if !accessor.IsValid() || accessor.Kind() != reflect.Func || accessor.IsNil() {
			continue
		}
		results := accessor.Call([]reflect.Value{reflect.ValueOf(state)})
		if len(results) == 1 && results[0].Kind() == reflect.Ptr {
			covered[results[0].Pointer()] = struct{}{}
		}
	}
	stateValue := reflect.ValueOf(state).Elem()
	planValue := reflect.ValueOf(plan).Elem()
	for i := range stateValue.NumField() {
		target := stateValue.Field(i)
		if !target.CanSet() {
			continue
		}
		if _, claimed := covered[target.Addr().Pointer()]; claimed {
			continue
		}
		value, ok := planValue.Field(i).Interface().(attr.Value)
		if !ok || value.IsNull() || value.IsUnknown() {
			continue
		}
		target.Set(planValue.Field(i))
	}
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

	if r.Spec.Patch != nil {
		if model := r.createPatched(ctx, req, resp, &data, site, prefetched); model != nil {
			resp.Diagnostics.Append(
				resp.Identity.SetAttribute(ctx, path.Root("id"), (*r.Spec.ID(model)))...)
		}
		return
	}

	// Config is read ahead of ToSDK for BeforeSend, which needs to see what
	// the practitioner actually wrote.
	var config M
	if r.Spec.BeforeSend != nil {
		resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	sdk, diags := r.Spec.ToSDK(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.Spec.BeforeSend != nil {
		// No prior state exists yet on create; the zero model is the honest
		// answer, matching AfterReceive's own zero-prior case (a list read).
		var noPrior M
		resp.Diagnostics.Append(r.Spec.BeforeSend(ctx, &config, &data, noPrior, sdk, prefetched)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	created, err := r.createObject(ctx, site, sdk, &data)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating "+r.Spec.Subject, DiagErrorText(err))
		return
	}
	// An adopting create's object already existed, so a missing id there is
	// a backend that failed to identify it, not a create the controller
	// dropped.
	if r.Spec.Backend.CreateFields != nil && (created == nil || r.Spec.Backend.GetID(created) == "") {
		resp.Diagnostics.AddError("Error Creating "+r.Spec.Subject,
			"The controller returned the "+r.Spec.Subject+" without an id, so it "+
				"cannot be tracked in state.")
		return
	}
	// Network 11 answers a create on a retired v1 collection with rc "ok"
	// and stores nothing; the only sign is a reply with no id.
	if created == nil || r.Spec.Backend.GetID(created) == "" {
		resp.Diagnostics.AddError("Error Creating "+r.Spec.Subject, noIDDetail)
		return
	}
	// prior is the plan here, before ToModel overwrites data.
	prior := data
	resp.Diagnostics.Append(r.Spec.ToModel(ctx, created, &data, site)...)
	resp.Diagnostics.Append(r.afterReceive(ctx, created, &data, prior, prefetched)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The response doesn't outrank the plan for a value the plan set (a
	// partial encoder response would otherwise read as an inconsistent
	// result); the response only fills what the plan left null or unknown.
	r.Spec.ApplyPlanToState(&prior, &data)
	resp.Diagnostics.Append(
		resp.Identity.SetAttribute(ctx, path.Root("id"), (*r.Spec.ID(&data)))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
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
	// AfterReceive runs here too, or an attribute the field list can't
	// express would be populated on create and blank on every refresh.
	prefetched, prefetchDiags := r.prefetch(ctx, site)
	resp.Diagnostics.Append(prefetchDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// prior is the state here -- what the last apply recorded.
	prior := data
	resp.Diagnostics.Append(
		r.receive(ctx, found, &data, prior, site, justImported(req.State.Raw), prefetched)...)
	// A stored identity stands, unless the id itself moved: Network 11 re-keys
	// objects, and a GET by the old id can answer under the new one.
	if !HasStoredIdentity(req.Identity) ||
		(*r.Spec.ID(&prior)).ValueString() != (*r.Spec.ID(&data)).ValueString() {
		resp.Diagnostics.Append(
			resp.Identity.SetAttribute(ctx, path.Root("id"), (*r.Spec.ID(&data)))...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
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
	// State first, and it matters: the update sends the state's values with
	// the plan's changes applied, so an unmentioned attribute keeps what the
	// controller last reported instead of reverting to a zero.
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

	if r.Spec.Patch != nil {
		if model := r.updatePatched(ctx, req, resp, &state, &plan); model != nil {
			resp.Diagnostics.Append(
				resp.Identity.SetAttribute(ctx, path.Root("id"), (*r.Spec.ID(model)))...)
		}
		return
	}

	// Captured before ApplyPlanToState overwrites state in place: this is
	// the only point in Update where the controller's last-known values and
	// the plan's are still two separate things, which is what BeforeSend's
	// prior parameter needs -- effective, right below, is state AFTER this
	// merge.
	priorState := state

	r.Spec.ApplyPlanToState(&plan, &state)
	// The merge above leaves hook-owned attributes at their old value, but
	// this state becomes AfterReceive's prior, so the hook needs the plan's.
	r.Spec.copyHookOwnedPlanValues(&plan, &state)
	site := r.Site(&state)

	// Config is read ahead of the mask and ToSDK for the same reason as
	// Create: BeforeSend needs to see what the practitioner actually wrote.
	var config M
	if r.Spec.BeforeSend != nil {
		resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	fields, err := r.Spec.WireFields(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject, DiagErrorText(err))
		return
	}
	sdk, sdkDiags := r.Spec.ToSDK(ctx, &state)
	resp.Diagnostics.Append(sdkDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := (*r.Spec.ID(&state)).ValueString()
	if id == "" {
		resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject,
			r.Spec.Subject+" patch has an empty ID")
		return
	}
	r.Spec.Backend.SetID(sdk, id)

	prefetched, prefetchDiags := r.prefetch(ctx, site)
	resp.Diagnostics.Append(prefetchDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.Spec.Backend.UpdateFields == nil {
		resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject,
			r.Spec.TypeName+" declares no Backend.UpdateFields, so there is no way to write it")
		return
	}

	if r.Spec.BeforeSend != nil {
		resp.Diagnostics.Append(r.Spec.BeforeSend(ctx, &config, &state, priorState, sdk, prefetched)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	if r.Spec.UnwritableWires != nil {
		unwritable := make(map[string]struct{})
		for _, name := range r.Spec.UnwritableWires(sdk) {
			unwritable[name] = struct{}{}
		}
		kept := fields[:0:0]
		for _, name := range fields {
			if _, drop := unwritable[name]; !drop {
				kept = append(kept, name)
			}
		}
		if len(kept) == 0 {
			resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject,
				r.Spec.TypeName+" reports every field in its update mask as unwritable, "+
					"so the write would say nothing; this is a descriptor fault rather "+
					"than a configuration one")
			return
		}
		fields = kept
	}

	updated, err := r.Spec.Backend.UpdateFields(ctx, site, sdk, fields...)
	if err != nil {
		resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject, DiagErrorText(err))
		return
	}
	// prior is state (with plan applied) here, not the raw plan: an attribute
	// the plan doesn't mention is absent there but present in state.
	prior := state
	resp.Diagnostics.Append(r.Spec.ToModel(ctx, updated, &state, site)...)
	resp.Diagnostics.Append(r.afterReceive(ctx, updated, &state, prior, prefetched)...)
	// The same plan-over-response rule as Create's tail, with the raw plan.
	r.Spec.ApplyPlanToState(&plan, &state)
	*r.Spec.Timeouts(&state) = *r.Spec.Timeouts(&plan)
	resp.Diagnostics.Append(
		resp.Identity.SetAttribute(ctx, path.Root("id"), (*r.Spec.ID(&state)))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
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
		// empty; core hands the handle over via req.Identity instead, per the
		// one-attribute identity schema every surface shares.
		var identityID types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &identityID)...)
		if resp.Diagnostics.HasError() {
			return
		}
		handle = identityID.ValueString()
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
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("site"), parts[0])...)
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

func (r *Resource[M, S]) afterReceive(
	ctx context.Context,
	sdk *S,
	model *M,
	prior M,
	prefetched any,
) diag.Diagnostics {
	if r.Spec.AfterReceive == nil {
		return nil
	}
	return r.Spec.AfterReceive(ctx, sdk, model, prior, prefetched)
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

	// IdentityVersion is the identity schema version this resource serves.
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

// IdentitySchema is one attribute on every managed surface in this provider:
// the controller's opaque id, required for import.
func (r *Resource[M, S]) IdentitySchema(
	_ context.Context,
	_ resource.IdentitySchemaRequest,
	resp *resource.IdentitySchemaResponse,
) {
	resp.IdentitySchema = identityschema.Schema{
		Version: r.SchemaSpec.IdentityVersion,
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{RequiredForImport: true},
		},
	}
}

func (r *Resource[M, S]) UpgradeIdentity(context.Context) map[int64]resource.IdentityUpgrader {
	return IdentityUpgraders(r.SchemaSpec.IdentityVersion)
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

// createObject sends the new object, masked when the surface asked for that.
// A descriptor with neither would nil-panic at the send -- a stack trace
// pointing at the kit instead of a diagnostic naming the descriptor that's
// actually wrong.
func (r *Resource[M, S]) createObject(
	ctx context.Context,
	site string,
	sdk *S,
	plan *M,
) (*S, error) {
	if r.Spec.Backend.CreateFields == nil {
		if r.Spec.Backend.Create == nil {
			return nil, fmt.Errorf(
				"%s declares neither Backend.Create nor Backend.CreateFields, "+
					"so there is no way to create it", r.Spec.TypeName)
		}
		return r.Spec.Backend.Create(ctx, site, sdk)
	}
	if r.Spec.Backend.Create != nil {
		return nil, fmt.Errorf(
			"%s declares both Backend.Create and Backend.CreateFields; "+
				"exactly one of them writes the new object", r.Spec.TypeName)
	}
	fields, err := r.Spec.maskFields(plan)
	if err != nil {
		return nil, err
	}
	// Adopting an object with nothing to write reaches the goal state
	// without a write: the object already exists. An empty patch would
	// look like success while sending nothing.
	if len(fields) == 0 {
		return r.Spec.Backend.Read(ctx, site, (*r.Spec.ID(plan)).ValueString())
	}
	return r.Spec.Backend.CreateFields(ctx, site, sdk, fields...)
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
