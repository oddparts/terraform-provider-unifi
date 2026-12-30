package resourcekit

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// written is what finishing a create or update needs to know about it.
type written[M, S any] struct {
	site       string
	answer     *S
	known      *M // the plan, with unknowns filled from the prior state
	prior      tftypes.Value
	config     tfsdk.Config
	plan       tfsdk.Plan
	prefetched any
}

func (r *Resource[M, S]) createPatched(
	ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse,
	plan *M, site string, prefetched any,
) *M {
	var config M
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(emptyWriteOnly(ctx, req.Config)...)
	if resp.Diagnostics.HasError() {
		return nil
	}
	created, diags, err := r.Spec.Patch.create(ctx, r.Spec.Fields, site,
		Change[M]{Config: &config, Plan: plan, Next: plan, Prefetched: prefetched})
	resp.Diagnostics.Append(diags...)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating "+r.Spec.Subject, DiagErrorText(err))
	}
	if resp.Diagnostics.HasError() {
		return nil
	}
	if created == nil || r.Spec.Backend.GetID(created) == "" {
		resp.Diagnostics.AddError("Error Creating "+r.Spec.Subject, noIDDetail)
		return nil
	}
	model, diags := r.finish(ctx, written[M, S]{
		site: site, answer: created, known: plan, prior: tftypes.NewValue(req.Plan.Raw.Type(), nil),
		config: req.Config, plan: req.Plan, prefetched: prefetched,
	}, &resp.State)
	resp.Diagnostics.Append(diags...)
	return model
}

func (r *Resource[M, S]) updatePatched(
	ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse,
	prior, plan *M,
) *M {
	var config M
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(emptyWriteOnly(ctx, req.Config)...)
	next := r.Spec.fillPlanned(plan, prior)
	site := r.Site(&next)
	id := r.Spec.ID(prior).ValueString()
	if id == "" {
		resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject, r.Spec.Subject+" patch has an empty ID")
	}
	prefetched, diags := r.prefetch(ctx, site)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return nil
	}
	updated, diags, err := r.Spec.Patch.update(ctx, r.Spec.Fields, site, id,
		Change[M]{Config: &config, Plan: plan, Prior: prior, Next: &next, Prefetched: prefetched})
	resp.Diagnostics.Append(diags...)
	if updated == nil && err == nil && !diags.HasError() {
		// Nothing the controller stores changed.
		updated, err = r.Spec.Backend.Read(ctx, site, id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error Updating "+r.Spec.Subject, DiagErrorText(err))
	}
	if resp.Diagnostics.HasError() {
		return nil
	}
	model, diags := r.finish(ctx, written[M, S]{
		site: site, answer: updated, known: &next, prior: req.State.Raw,
		config: req.Config, plan: req.Plan, prefetched: prefetched,
	}, &resp.State)
	resp.Diagnostics.Append(diags...)
	return model
}

// finish turns the answer to a write into state. State holds what the
// controller reported; a value the practitioner wrote and the controller did
// not keep is an error naming the attribute. On create it is a warning, as an
// error would taint the new object and have the next apply replace it. It is a
// warning too for a value the update did not send, because it did not change.
func (r *Resource[M, S]) finish(
	ctx context.Context, w written[M, S], state *tfsdk.State,
) (*M, diag.Diagnostics) {
	model, diags := r.settle(ctx, w, w.answer, state)
	if diags.HasError() {
		return model, diags
	}
	dropped, stale := unkept(w.prior, w.config.Raw, w.plan.Raw, state)
	if len(dropped)+len(stale) > 0 && r.Spec.Backend.Read != nil {
		// An answer to a write can be partial, so ask before accusing.
		again, err := r.Spec.Backend.Read(ctx, w.site, r.Spec.Backend.GetID(w.answer))
		if err != nil {
			keepPlanned(w.plan.Raw, state)
			diags.AddWarning(r.Spec.Subject+" Not Verified",
				"The controller accepted the write, but its answer did not show the configured value of: "+
					strings.Join(append(dropped, stale...), ", ")+". Reading it again failed: "+DiagErrorText(err)+
					" State holds what was planned, and the next refresh what the controller has.")
			return model, diags
		}
		model, diags = r.settle(ctx, w, again, state)
		dropped, stale = unkept(w.prior, w.config.Raw, w.plan.Raw, state)
	}
	warnStale(r.Spec.Subject, stale, &diags)
	if diags.HasError() || len(dropped) == 0 {
		return model, diags
	}
	const summary = " Not Stored As Configured"
	detail := "The controller accepted the write but did not keep the configured value of: " +
		strings.Join(dropped, ", ") + ". The controller may not support this value on this " +
		"site or device, or another setting may override it."
	if w.prior.IsNull() {
		keepPlanned(w.plan.Raw, state)
		diags.AddWarning(r.Spec.Subject+summary, detail+" The next plan will propose it again.")
		return model, diags
	}
	diags.AddError(r.Spec.Subject+summary, detail+" State holds what the controller reports instead.")
	return model, diags
}

func (r *Resource[M, S]) settle(
	ctx context.Context, w written[M, S], answer *S, state *tfsdk.State,
) (*M, diag.Diagnostics) {
	model := *w.known
	diags := r.receive(ctx, answer, &model, w.site,
		Received[M]{Known: *w.known, Written: true, Prefetched: w.prefetched})
	diags.Append(state.Set(ctx, &model)...)
	if diags.HasError() {
		return &model, diags
	}
	known := tfsdk.State{Schema: w.plan.Schema, Raw: w.plan.Raw}
	diags.Append(known.Set(ctx, w.known)...)
	diags.Append(keepWithheldSecrets(ctx, known, state,
		r.Spec.ElementKeys, r.Spec.ClearedWhenEmpty, r.Spec.readsWithheld())...)
	return &model, diags
}

// keepPlanned puts the planned values into state, as core insists on them
// until the next refresh.
func keepPlanned(plan tftypes.Value, state *tfsdk.State) {
	for _, at := range Unmet(plan, state.Raw) {
		planned, _ := valueAt(plan, at)
		state.Raw = replaceAt(state.Raw, at, planned)
	}
}

func warnStale(subject string, stale []string, diags *diag.Diagnostics) {
	if len(stale) > 0 {
		diags.AddWarning(subject+" Differs On The Controller",
			"The controller holds another value than the configuration for: "+strings.Join(stale, ", ")+
				". The configuration did not change it, so this update left it alone. The next plan will "+
				"propose the configured value.")
	}
}

// unkept names what the practitioner asked for and state does not hold, and
// apart from that what the update had no change to send for. There, and for a
// value nobody configured, core still insists on what was planned, so the
// plan's stands until the next refresh.
func unkept(prior, config, plan tftypes.Value, state *tfsdk.State) (names, stale []string) {
	for _, at := range Unmet(plan, state.Raw) {
		configured, asked := valueAt(config, at)
		planned, _ := valueAt(plan, at)
		before, had := valueAt(prior, at)
		removed := planned.IsNull() && had && !before.IsNull()
		if unchanged(prior, plan, at) {
			if asked && !configured.IsNull() {
				stale = append(stale, dottedPath(at))
			}
			state.Raw = replaceAt(state.Raw, at, planned)
			continue
		}
		if asked && !configured.IsNull() || removed {
			names = append(names, dottedPath(at))
			continue
		}
		state.Raw = replaceAt(state.Raw, at, planned)
	}
	slices.Sort(names)
	slices.Sort(stale)
	return slices.Compact(names), slices.Compact(stale)
}

// unchanged reports that prior and plan hold the same at a path, or at the
// list it is in, which is written whole.
func unchanged(prior, plan tftypes.Value, at *tftypes.AttributePath) bool {
	whole := tftypes.NewAttributePath()
	for _, step := range at.Steps() {
		if _, name := step.(tftypes.AttributeName); !name {
			break
		}
		whole = tftypes.NewAttributePathWithSteps(append(whole.Steps(), step))
	}
	before, had := valueAt(prior, whole)
	planned, ok := valueAt(plan, whole)
	return !prior.IsNull() && had && ok && planned.IsFullyKnown() && before.Equal(planned)
}

func valueAt(root tftypes.Value, at *tftypes.AttributePath) (tftypes.Value, bool) {
	found, _, err := tftypes.WalkAttributePath(root, at)
	if err != nil {
		return tftypes.Value{}, false
	}
	value, ok := found.(tftypes.Value)
	return value, ok
}

func replaceAt(root tftypes.Value, at *tftypes.AttributePath, with tftypes.Value) tftypes.Value {
	replaced, err := tftypes.Transform(root, func(here *tftypes.AttributePath, now tftypes.Value) (tftypes.Value, error) {
		if here.Equal(at) {
			return with, nil
		}
		return now, nil
	})
	if err != nil {
		return root
	}
	return replaced
}

// receive reads one answer into model.
func (r *Resource[M, S]) receive(
	ctx context.Context, sdk *S, model *M, site string, in Received[M],
) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, field := range r.Spec.Fields {
		if reader, ok := field.(receiver[M, S]); ok {
			diags.Append(reader.receive(ctx, sdk, in, model)...)
			continue
		}
		diags.Append(field.ToModel(ctx, sdk, model)...)
	}
	*r.Spec.ID(model) = types.StringValue(r.Spec.Backend.GetID(sdk))
	*r.Spec.Site(model) = types.StringValue(site)
	eachAttribute(&in.Known, model, reconcile(ctx))
	for _, field := range r.Spec.Fields {
		inner, _ := checked(field)
		if index, ok := inner.(Int64PtrField[M, S]); ok && index.OmitUnknown && *index.SDK(sdk) == nil {
			*index.Model(model) = types.Int64Null() // which is not the zero reconcile takes it for
		}
	}
	return diags
}

// readsWithheld names the secrets whose own field decides what a missing
// value means.
func (s Spec[M, S]) readsWithheld() []string {
	var model M
	offsets := tfsdkOffsets(&model)
	var names []string
	for _, field := range s.Fields {
		if secret, ok := field.(interface{ readsWithheld(model *M) any }); ok {
			names = append(names, offsets[reflect.ValueOf(secret.readsWithheld(&model)).Pointer()])
		}
	}
	return names
}

// justImported reports a state holding nothing but the handle an import sets.
func justImported(state tftypes.Value) bool {
	var held map[string]tftypes.Value
	if state.As(&held) != nil {
		return false
	}
	for name, value := range held {
		if name != "id" && name != "site" && name != "name" && !value.IsNull() {
			return false
		}
	}
	return true
}

const noIDDetail = "The controller accepted the create but returned no id, so nothing was " +
	"stored. On UniFi Network 11 this collection no longer takes new " +
	"objects: a site on the zone-based firewall replaces classic firewall " +
	"rules and DPI groups with firewall policies."

// tfsdkOffsets maps each model field's address to its tfsdk tag.
func tfsdkOffsets(model any) map[uintptr]string {
	out := map[uintptr]string{}
	value := reflect.ValueOf(model).Elem()
	typ := value.Type()
	for i := range typ.NumField() {
		tag := typ.Field(i).Tag.Get("tfsdk")
		if tag == "" {
			continue
		}
		out[value.Field(i).Addr().Pointer()] = tag
	}
	return out
}
