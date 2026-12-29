package resourcekit

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// Document is one controller document a section reads and writes. A
// SpecSection's primary Spec is one; Extra holds the rest, over the same
// section model, each masking only the fields it maps.
type Document[SM any] interface {
	// Write sends the fields of plan that this document maps and that the
	// plan set; an empty mask is a no-op, not an error (the document is
	// unconfigured). prior accumulates the fields this document's own
	// response covers -- the same model Extra shares with the primary and
	// with each other, since they map disjoint fields of it. verb
	// ("Creating"/"Updating") only reaches diagnostic text, the same
	// contract as Section[M].Write's own verb. A write-time not-found is
	// reported through OnWriteNotFound (see SpecDocument).
	Write(ctx context.Context, site string, plan *SM, prior *SM, verb string) diag.Diagnostics
	// Read decodes this document's fields into model, leaving every other
	// field untouched. A read-time not-found is reported through
	// OnReadNotFound (see SpecDocument).
	Read(ctx context.Context, site string, model *SM) diag.Diagnostics
}

// SpecDocument adapts a Spec[SM, S] + Backend[S] into a Document[SM]. It is
// what an Extra is made of; the primary Spec on a SpecSection is one too.
//
// Read and Write not-found default to opposite things, because the two
// mean different things by default: a read-time not-found is ordinarily
// benign (the document simply doesn't exist yet on this controller --
// usg_geo, ips_suppression on a site that never configured either), while
// a write-time not-found means the plan's own write failed to land
// anywhere, the same as any other write error. Hence two separate hooks
// rather than one shared by both paths with a caller-side switch on which
// path is calling.
type SpecDocument[SM any, S any] struct {
	Spec Spec[SM, S]
	// OnReadNotFound turns a Read's not-found into diagnostics; nil means
	// "leave the model's fields as they are, no diagnostic".
	OnReadNotFound func(err error) diag.Diagnostics
	// OnWriteNotFound turns a Write's not-found into diagnostics; nil means
	// today's behaviour -- the same "Error <verb> <Subject>" diagnostic any
	// other write failure produces (usg_geo's own "Geo IP Filtering Not
	// Supported By This Controller" is what a document sets this to
	// instead).
	OnWriteNotFound func(err error) diag.Diagnostics
}

// specDocumentWrite is the mask/send/merge machinery a document's write
// needs, shared by SpecDocument.Write and SpecSection.Write's own primary
// step: build the SDK struct from plan, mask it down to what the plan
// actually set, send it, and merge the response's fields onto model. The
// returned *S is nil when the mask was empty, or when the send failed --
// neither is treated as a reason to run the primary's own AfterReceive
// hook. UpdateFields' own not-found routes through onNotFound only when
// it's set; nil falls through to the same errSummary diagnostic every
// other write error produces, which is both the primary's permanent
// behaviour (it has no hook of its own) and an Extra's default until it
// opts into something else.
func specDocumentWrite[SM any, S any](
	ctx context.Context, spec Spec[SM, S], site, errSummary string, plan, model *SM,
	onNotFound func(error) diag.Diagnostics,
) (*S, diag.Diagnostics) {
	var diags diag.Diagnostics
	if spec.Patch != nil {
		// A section exists before anyone writes it, so this is an update of
		// one with nothing known, never a create.
		change := Change[SM]{Config: plan, Plan: plan, Prior: new(SM), Next: plan}
		body, d := spec.Patch.body(ctx, spec.Fields, change)
		diags.Append(d...)
		if diags.HasError() || string(body) == "{}" {
			return nil, diags
		}
		updated, d, err := spec.Patch.update(ctx, spec.Fields, site, "", change)
		diags.Append(d...)
		if err != nil {
			diags.Append(documentWriteError(err, errSummary, onNotFound)...)
			return nil, diags
		}
		diags.Append(spec.ToModel(ctx, updated, model, "")...)
		return updated, diags
	}
	sdk, d := spec.ToSDK(ctx, plan)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}

	fields, err := spec.maskFields(plan)
	if err != nil {
		diags.AddError(errSummary, DiagErrorText(err))
		return nil, diags
	}
	if len(fields) == 0 {
		return nil, diags
	}

	updated, err := spec.Backend.UpdateFields(ctx, site, sdk, fields...)
	if err != nil {
		diags.Append(documentWriteError(err, errSummary, onNotFound)...)
		return nil, diags
	}

	diags.Append(spec.ToModel(ctx, updated, model, "")...)
	return updated, diags
}

func documentWriteError(err error, summary string, onNotFound func(error) diag.Diagnostics) diag.Diagnostics {
	var notFound *ui.NotFoundError
	if errors.As(err, &notFound) && onNotFound != nil {
		return onNotFound(err)
	}
	return diag.Diagnostics{diag.NewErrorDiagnostic(summary, DiagErrorText(err))}
}

func (d SpecDocument[SM, S]) Write(ctx context.Context, site string, plan, prior *SM, verb string) diag.Diagnostics {
	_, diags := specDocumentWrite(ctx, d.Spec, site, "Error "+verb+" "+d.Spec.Subject, plan, prior, d.OnWriteNotFound)
	if diags.HasError() {
		return diags
	}
	// The response doesn't outrank the plan for a value the plan set -- the
	// same rule the primary applies via Spec.ApplyPlanToState. Only this
	// document's OWN fields, not the section-wide uncovered-value catch-up
	// ApplyPlanToState also runs: an Extra's Fields are a slice of a model it
	// shares with the primary (and any sibling Extras), so applying the
	// catch-up here would treat the primary's own attributes as uncovered
	// and overwrite them -- see applyOwnFieldsToState's own comment.
	if d.Spec.Patch == nil {
		d.Spec.applyOwnFieldsToState(plan, prior)
	}
	return diags
}

// specDocumentRead is the fetch/merge machinery a document's read needs,
// shared by SpecDocument.Read and SpecSection.Read's own primary step. The
// returned *S is nil on any error, not-found included, since only a
// successful fetch has one to hand the primary's own AfterReceive hook.
// UpdateFields' not-found routes through onNotFound only when it's set;
// nil means silence -- model is left exactly as ToModel would leave it
// untouched, which is the right default for a document that may simply not
// exist yet. The primary always supplies its own onNotFound to keep its
// permanent "any error is an error" behaviour instead.
func specDocumentRead[SM any, S any](
	ctx context.Context, spec Spec[SM, S], site string, model *SM,
	onNotFound func(error) diag.Diagnostics,
) (*S, diag.Diagnostics) {
	var diags diag.Diagnostics
	sdk, err := spec.Backend.Read(ctx, site, "")
	if err != nil {
		var notFound *ui.NotFoundError
		if errors.As(err, &notFound) {
			if onNotFound != nil {
				diags.Append(onNotFound(err)...)
			}
			return nil, diags
		}
		diags.AddError("Error Reading "+spec.Subject, DiagErrorText(err))
		return nil, diags
	}
	diags.Append(spec.ToModel(ctx, sdk, model, "")...)
	return sdk, diags
}

func (d SpecDocument[SM, S]) Read(ctx context.Context, site string, model *SM) diag.Diagnostics {
	_, diags := specDocumentRead(ctx, d.Spec, site, model, d.OnReadNotFound)
	return diags
}

// SpecSection serves one Composite[M] section from a Spec[SM, S] instead of
// a hand-written read/write pair. M is the whole
// resource's model (settingResourceModel); SM is this section's own model,
// decoded out of one types.Object attribute of M; S is the SDK struct
// Spec.Backend reads and writes.
type SpecSection[M any, SM any, S any] struct {
	SectionName string
	// Get and Set reach the section's own attribute on the whole model --
	// the same types.Object this type's own Configured and Read null-arm
	// work against, below.
	Get func(*M) *types.Object
	Set func(*M, types.Object)
	// AttrTypes types the section's object in state; it must match the
	// schema's nested object exactly, the same contract as ObjectField's.
	AttrTypes map[string]attr.Type

	Spec Spec[SM, S]

	// Extra holds documents beyond the primary, over the same section
	// model: usg writes usg and (only when configured) usg_geo; ips writes
	// ips and ips_suppression. Written after Spec, in order, each masking
	// only the fields it maps -- an empty mask skips that Extra's write
	// without erroring, since it may simply be unconfigured. Read after
	// Spec, in order, and always: an Extra's fields hydrate from the
	// controller regardless of whether its write ran, the same way the
	// primary's own unconfigured fields do.
	Extra []Document[SM]

	// AfterReceive runs after every ToModel, on both Write and Read: model
	// has already been overwritten field-by-field from the SDK struct, and
	// prior is the section's own plan value -- what the practitioner
	// configured, decoded the same way Get/decode would. mgmt's descriptor
	// uses this to null every attribute the plan didn't set (parity with
	// today's mgmtSettingToModel) and to restore ssh_password, which the
	// controller never echoes back. Distinct from Spec.AfterReceive: that
	// one also carries a Prefetch result no section needs, and running it
	// from both Write and Read (as this field's contract requires) would
	// double the prefetch plumbing for no section's actual benefit.
	AfterReceive func(ctx context.Context, sdk *S, model *SM, prior SM) diag.Diagnostics
}

func (s SpecSection[M, SM, S]) Name() string { return s.SectionName }

func (s SpecSection[M, SM, S]) Configured(_ context.Context, plan *M) bool {
	object := *s.Get(plan)
	return !object.IsNull() && !object.IsUnknown()
}

func (s SpecSection[M, SM, S]) decode(ctx context.Context, object types.Object) (SM, diag.Diagnostics) {
	var model SM
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return model, diags
}

func (s SpecSection[M, SM, S]) encode(ctx context.Context, model SM) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, s.AttrTypes, model)
}

func (s SpecSection[M, SM, S]) runAfterReceive(
	ctx context.Context, sdk *S, model *SM, prior SM,
) diag.Diagnostics {
	if s.AfterReceive == nil {
		return nil
	}
	return s.AfterReceive(ctx, sdk, model, prior)
}

// reconcile keeps the known spelling of a zero the controller reports as
// absent, on the patch path as a resource does.
func (s SpecSection[M, SM, S]) reconcile(ctx context.Context, known, model *SM) {
	if s.Spec.Patch != nil {
		eachAttribute(known, model, reconcile(ctx))
	}
}

// primaryReadNotFoundText is the primary's own OnReadNotFound: it
// reproduces the plain "Error Reading <Subject>" diagnostic the primary
// has always reported on any error, so routing its Read through the same
// specDocumentRead machinery an Extra uses does not turn a read-time
// not-found silent -- the primary has no hook of its own to opt into that.
// Write needs no equivalent: specDocumentWrite's own nil-onNotFound default
// already reproduces the primary's write behaviour exactly.
func primaryReadNotFoundText(summary string) func(error) diag.Diagnostics {
	return func(err error) diag.Diagnostics {
		var diags diag.Diagnostics
		diags.AddError(summary, DiagErrorText(err))
		return diags
	}
}

// Write decodes the plan's section object, sends only the fields the plan
// set, and writes the refreshed result back onto plan's own attribute --
// mirroring Resource[M,S]'s Create/Update tail, even though a Composite's
// own Read runs again right after and will overwrite whatever this leaves,
// since a section is unit-tested through Write alone as often as through
// the whole Composite.
func (s SpecSection[M, SM, S]) Write(
	ctx context.Context, site string, plan, _ *M, verb string,
) diag.Diagnostics {
	var diags diag.Diagnostics
	planModel, d := s.decode(ctx, *s.Get(plan))
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	// fresh starts as a copy of the plan so a field no Field on this Spec
	// covers -- an Extra-only attribute like usg_geo's -- carries the
	// plan's own value forward until that Extra's own Read or Write
	// contributes the controller's.
	fresh := planModel
	errSummary := "Error " + verb + " " + s.Spec.Subject
	// No onNotFound: specDocumentWrite's own nil default already reproduces
	// the primary's permanent "any error is an error" behaviour.
	updated, d := specDocumentWrite(ctx, s.Spec, site, errSummary, &planModel, &fresh, nil)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if updated == nil && len(s.Extra) == 0 {
		// A configured-but-empty section object with nothing else to write
		// either: nothing the plan set, so nothing to do. WireFields would
		// refuse this for a whole resource; a section's empty object is a
		// legitimate no-op instead.
		return diags
	}
	if updated != nil && s.Spec.Patch == nil {
		// The response doesn't outrank the plan for a value the plan set,
		// the same rule Resource[M,S]'s Create/Update tail applies.
		s.Spec.ApplyPlanToState(&planModel, &fresh)
	}

	// Extra, in order; the first error aborts before later Extras, the same
	// rule Composite applies across sections. AfterReceive runs AFTER this
	// loop, not before: an Extra's own specDocumentWrite merges every field
	// its Spec maps -- not just the ones the plan set -- out of the
	// controller's response (spec.ToModel over the full Backend.UpdateFields
	// reply), so a field the Extra maps but the plan left null would be
	// re-hydrated with the controller's value if AfterReceive had already
	// nulled it before the Extra ran.
	for _, extra := range s.Extra {
		diags.Append(extra.Write(ctx, site, &planModel, &fresh, verb)...)
		if diags.HasError() {
			return diags
		}
	}

	// Once, over the fully merged model, with the plan as it stood before
	// any document wrote (planModel, decoded above) as prior -- never fresh,
	// which by now carries every document's response.
	diags.Append(s.runAfterReceive(ctx, updated, &fresh, planModel)...)
	s.reconcile(ctx, &planModel, &fresh)
	if diags.HasError() {
		return diags
	}

	object, d := s.encode(ctx, fresh)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	s.Set(plan, object)
	return diags
}

// Read fetches the section fresh when the plan configures it, or writes
// null onto out when it does not, per Configured's own check.
func (s SpecSection[M, SM, S]) Read(
	ctx context.Context, site string, plan, out *M,
) diag.Diagnostics {
	var diags diag.Diagnostics
	if !s.Configured(ctx, plan) {
		s.Set(out, types.ObjectNull(s.AttrTypes))
		return diags
	}

	planModel, d := s.decode(ctx, *s.Get(plan))
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	var model SM
	sdk, d := specDocumentRead(ctx, s.Spec, site, &model,
		primaryReadNotFoundText("Error Reading "+s.Spec.Subject))
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	// Extra, in order and unconditionally -- an Extra's fields hydrate from
	// the controller even when its write was skipped as unconfigured, the
	// same way the primary's own unset fields do.
	for _, extra := range s.Extra {
		diags.Append(extra.Read(ctx, site, &model)...)
		if diags.HasError() {
			return diags
		}
	}

	diags.Append(s.runAfterReceive(ctx, sdk, &model, planModel)...)
	s.reconcile(ctx, &planModel, &model)
	if diags.HasError() {
		return diags
	}

	object, d := s.encode(ctx, model)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	s.Set(out, object)
	return diags
}
