package resourcekit

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	uitypes "oddparts.dev/go-unifi/unifi/types"
)

// Change is one create or update as a field sees it.
type Change[M any] struct {
	Config *M // what the practitioner wrote, write-only values included
	Plan   *M // unknown where the controller decides
	Prior  *M // the stored state, nil on create
	// Next is what the object should hold: the plan, with each unknown
	// replaced by the prior value. On create the unknowns remain.
	Next       *M
	Prefetched any
}

// Received is what surrounds one answer from the controller.
type Received[M any] struct {
	// Known is the planned model after a write and the stored one on a
	// refresh. A list result has none and sees the zero model, all null.
	Known      M
	Imported   bool // the read that fills a just-imported resource
	Written    bool // the answer to a create or update
	Prefetched any
}

// PatchField is a Field that writes itself into an SDK patch P.
type PatchField[M, S, P any] interface {
	Field[M, S]
	Apply(ctx context.Context, c Change[M], p *P) diag.Diagnostics
}

// receiver is a field that needs more than the answer to read itself.
type receiver[M, S any] interface {
	receive(ctx context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics
}

// Clear is how a removed optional attribute is taken off the controller.
type Clear int

const (
	keepCleared Clear = iota
	// ClearDelete removes the key. Only an endpoint that replaces the whole
	// object can do that; the SDK refuses it on a merging one.
	ClearDelete
	// ClearZero writes the type's zero value.
	ClearZero
	// ClearNull writes an explicit null.
	ClearNull
)

// valueField is a kind that carries one SDK member of type T.
type valueField[M, S, T any] interface {
	Field[M, S]
	held(model *M) attr.Value
	// sent is the member as ToSDK left it, nil when absent. optional says ToSDK
	// decides by itself what to leave out, so a create sends what it put there.
	sent(sdk *S) (value *T, optional bool)
}

// Patched makes field write the patch member to addresses. With no clear, an
// attribute removed from configuration is reported rather than written.
func Patched[M, S, P, T any](
	field valueField[M, S, T], to func(*P) *ui.Opt[T], removed ...Clear,
) PatchField[M, S, P] {
	return PatchedAs(field, to, func(v T) T { return v }, removed...)
}

// PatchedAs is Patched for a member the patch types differently, as a v2
// nested object's patch is.
func PatchedAs[M, S, P, T, W any](
	field valueField[M, S, T], to func(*P) *ui.Opt[W], as func(T) W, removed ...Clear,
) PatchField[M, S, P] {
	return patched[M, S, P, T, ui.Opt[W]]{
		Field: field, value: field, to: to, clear: removed,
		opt: opt[T, ui.Opt[W]]{
			set:  func(v T) ui.Opt[W] { return ui.Set(as(v)) },
			null: ui.Null[W], remove: ui.Delete[W],
		},
		nested: narrowOpt[W],
	}
}

// PatchedSlice is Patched for an array member.
func PatchedSlice[M, S, P, E any](
	field valueField[M, S, []E], to func(*P) *ui.OptSlice[E], removed ...Clear,
) PatchField[M, S, P] {
	return patched[M, S, P, []E, ui.OptSlice[E]]{
		Field: field, value: field, to: to, clear: removed,
		opt: opt[[]E, ui.OptSlice[E]]{set: ui.SetSlice[E], null: ui.NullSlice[E], remove: ui.DeleteSlice[E]},
	}
}

// opt is how to build one patch member O from a value T.
type opt[T, O any] struct {
	set          func(T) O
	null, remove func() O
}

type patched[M, S, P, T, O any] struct {
	Field[M, S]
	value valueField[M, S, T]
	to    func(*P) *O
	opt   opt[T, O]
	clear []Clear
	// nested narrows a member that is a patch of its own.
	nested func(now, was *O)
}

// Inner exposes the wrapped field to the descriptor checks.
func (f patched[M, S, P, T, O]) Inner() Field[M, S] { return f.Field }

func (f patched[M, S, P, T, O]) Apply(ctx context.Context, c Change[M], p *P) diag.Diagnostics {
	planned := f.SetInPlan(c.Plan)
	if !planned && c.Prior != nil {
		// A zero that WriteWhen holds back is one the controller refuses, so it
		// is cleared as a removed value is.
		value := f.value.held(c.Plan)
		if !value.IsUnknown() && (value.IsNull() || IsZero(ctx, value)) && !f.value.held(c.Prior).IsNull() {
			f.unset(p)
		}
		return nil
	}
	var staged S
	diags := f.ToSDK(ctx, c.Next, &staged)
	value, optional := f.value.sent(&staged)
	switch {
	case value != nil && (planned || optional && !unknownScalar(f.value.held(c.Next))):
		*f.to(p) = f.opt.set(*value)
	case planned && c.Prior != nil && !f.value.held(c.Prior).IsNull():
		// The kind holds back a "" or 0 the controller refuses. v1 refuses null too.
		f.unset(p)
	}
	return diags
}

// unknownScalar reports a single value the plan does not know, which a pointer
// field turns into a pointer to zero. An unknown list still creates as [].
func unknownScalar(value attr.Value) bool {
	switch value.(type) {
	case types.List, types.Set:
		return false
	}
	return value.IsUnknown()
}

func (f patched[M, S, P, T, O]) unset(p *P) {
	how := keepCleared
	if len(f.clear) > 0 {
		how = f.clear[0]
	}
	switch how {
	case ClearDelete:
		*f.to(p) = f.opt.remove()
	case ClearZero:
		var zero T
		*f.to(p) = f.opt.set(zero)
	case ClearNull:
		*f.to(p) = f.opt.null()
	case keepCleared:
	}
}

func (f patched[M, S, P, T, O]) member(p any) any {
	if p, ok := p.(*P); ok {
		return f.to(p)
	}
	return nil
}

// Patcher is the write half of a Spec on the patch path, with the patch type
// hidden from everything that does not write. An update that has nothing to
// send returns neither an object nor an error.
type Patcher[M, S any] interface {
	create(ctx context.Context, fields []Field[M, S], site string, c Change[M]) (*S, diag.Diagnostics, error)
	update(ctx context.Context, fields []Field[M, S], site, id string, c Change[M]) (*S, diag.Diagnostics, error)
	problems(typeName string, fields []Field[M, S]) []string
	body(ctx context.Context, fields []Field[M, S], c Change[M]) ([]byte, diag.Diagnostics)
}

// PatchBackend writes a resource through the SDK's typed patches. Create gets
// the change as well as the patch, for a surface whose create adopts an
// object it has to find first.
type PatchBackend[M, S, P any] struct {
	Create func(ctx context.Context, site string, c Change[M], p *P) (*S, error)
	Patch  func(ctx context.Context, site, id string, p *P) (*S, error)
	// Adopt, when set, takes over an object that Create was refused for. Its
	// patch holds what the configuration sets, without the create defaults.
	// It returns refused when there is nothing to adopt.
	Adopt func(ctx context.Context, site string, refused error, c Change[M], p *P) (*S, error)
	// Trim, when set, takes members back out of a patch before it is sent.
	Trim func(c Change[M], p *P)
	// Always names the members every update carries, for a controller that
	// refuses or misreads one without them.
	Always []string
	// Together names members that mean something only as a set: when one
	// changed, the update carries all of them. One name on its own is a nested
	// object that goes whole.
	Together [][]string
	// Complete, when set, adds what an update of the changed members has to
	// carry besides.
	Complete func(ctx context.Context, site, id string, c Change[M], p *P) error
}

func (b PatchBackend[M, S, P]) create(
	ctx context.Context, fields []Field[M, S], site string, c Change[M],
) (*S, diag.Diagnostics, error) {
	p, diags := b.patch(ctx, fields, c)
	if diags.HasError() {
		return nil, diags, nil
	}
	created, err := b.Create(context.WithValue(ctx, warnings{}, &diags), site, c, p)
	if err == nil || b.Adopt == nil {
		return created, diags, err
	}
	c.Plan, c.Next = c.Config, c.Config
	p, d := b.patch(ctx, fields, c)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags, nil
	}
	created, err = b.Adopt(context.WithValue(ctx, warnings{}, &diags), site, err, c, p)
	return created, diags, err
}

func (b PatchBackend[M, S, P]) update(
	ctx context.Context, fields []Field[M, S], site, id string, c Change[M],
) (*S, diag.Diagnostics, error) {
	p, changed, diags := b.changes(ctx, fields, c)
	if diags.HasError() || !changed {
		return nil, diags, nil
	}
	if b.Complete != nil {
		if err := b.Complete(ctx, site, id, c, p); err != nil {
			return nil, diags, err
		}
	}
	updated, err := b.Patch(context.WithValue(ctx, warnings{}, &diags), site, id, p)
	return updated, diags, err
}

type warnings struct{}

// Warn adds a warning to the write that ctx belongs to.
func Warn(ctx context.Context, summary, detail string) {
	if diags, ok := ctx.Value(warnings{}).(*diag.Diagnostics); ok {
		diags.AddWarning(summary, detail)
	}
}

func (b PatchBackend[M, S, P]) patch(
	ctx context.Context, fields []Field[M, S], c Change[M],
) (*P, diag.Diagnostics) {
	var diags diag.Diagnostics
	p := new(P)
	for _, field := range fields {
		if writer, ok := field.(PatchField[M, S, P]); ok {
			diags.Append(writer.Apply(ctx, c, p)...)
		}
	}
	if b.Trim != nil {
		b.Trim(c, p)
	}
	return p, diags
}

func (b PatchBackend[M, S, P]) body(
	ctx context.Context, fields []Field[M, S], c Change[M],
) ([]byte, diag.Diagnostics) {
	p, _, diags := b.changes(ctx, fields, c)
	body, err := json.Marshal(p)
	if err != nil {
		diags.AddError("Error Encoding The Patch", err.Error())
	}
	return body, diags
}

// PatchBody is the patch a change writes, as JSON, for a test to inspect.
func (s Spec[M, S]) PatchBody(ctx context.Context, plan, prior *M) (map[string]any, diag.Diagnostics) {
	next := *plan
	if prior != nil {
		next = s.fillPlanned(plan, prior)
	}
	body, diags := s.Patch.body(ctx, s.Fields, Change[M]{Config: plan, Plan: plan, Prior: prior, Next: &next})
	var members map[string]any
	if err := json.Unmarshal(body, &members); err != nil && !diags.HasError() {
		diags.AddError("Error Decoding The Patch", err.Error())
	}
	return members, diags
}

// CreateFrom adapts an SDK create that takes the read struct: the patch's
// members become the struct's, and the rest keep their zero values. A new
// object has no key to delete, so a Delete is left out.
func CreateFrom[M, S, P any](
	create func(ctx context.Context, site string, in *S) (*S, error),
) func(context.Context, string, Change[M], *P) (*S, error) {
	return func(ctx context.Context, site string, _ Change[M], p *P) (*S, error) {
		body, err := json.Marshal(p)
		if err != nil {
			return nil, fmt.Errorf("encode the new object: %w", err)
		}
		if body, err = withoutDeletes(body); err != nil {
			return nil, fmt.Errorf("encode the new object: %w", err)
		}
		in := new(S)
		if err := json.Unmarshal(body, in); err != nil {
			return nil, fmt.Errorf("build the new object: %w", err)
		}
		return create(ctx, site, in)
	}
}

func withoutDeletes(body json.RawMessage) (json.RawMessage, error) {
	if !uitypes.HasDelete(body) || body[0] != '{' {
		return body, nil
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(body, &members); err != nil {
		return nil, err
	}
	for name, value := range members {
		if uitypes.IsDelete(value) {
			delete(members, name)
			continue
		}
		kept, err := withoutDeletes(value)
		if err != nil {
			return nil, err
		}
		members[name] = kept
	}
	return json.Marshal(members)
}

// PatchProblems reports every field that cannot write itself, or that writes a
// member other than the wire it names.
func (s Spec[M, S]) PatchProblems() []string {
	if s.Patch == nil {
		return []string{s.TypeName + ": has no Patch, so nothing it maps is written"}
	}
	return s.Patch.problems(s.TypeName, s.Fields)
}

func (b PatchBackend[M, S, P]) problems(typeName string, fields []Field[M, S]) []string {
	p := new(P)
	tags := jsonOffsets(p)
	names := map[string]bool{}
	for _, tag := range tags {
		names[tag] = true
	}
	var problems []string
	report := func(format string, args ...any) {
		problems = append(problems, typeName+": "+fmt.Sprintf(format, args...))
	}
	for _, field := range fields {
		if _, readOnly := field.(interface{ Unwrap() Field[M, S] }); readOnly {
			continue
		}
		if more, ok := field.(extended[M, S, P]); ok {
			field = more.PatchField
		}
		if _, ok := field.(PatchField[M, S, P]); !ok {
			report("field %q does not write %T; wrap it in Patched", field.WireName(), *p)
			continue
		}
		if one, ok := field.(interface{ member(p any) any }); ok {
			wire := tags[reflect.ValueOf(one.member(p)).Pointer()]
			if wire != field.WireName() {
				report("field %q writes %q", field.WireName(), wire)
			}
			continue
		}
		for _, wire := range fieldWireNames(field) {
			if !names[wire] {
				report("field %q is not a member of %T", wire, *p)
			}
		}
	}
	sort.Strings(problems)
	return problems
}

// checked is the field the descriptor checks should look at, and its kind.
func checked[M, S any](field Field[M, S]) (inner Field[M, S], kind string) {
	for {
		wrapper, ok := field.(interface{ Inner() Field[M, S] })
		if !ok {
			break
		}
		field = wrapper.Inner()
	}
	kind, _, _ = strings.Cut(reflect.TypeOf(field).Name(), "[")
	return field, kind
}

// multiWireField is a field that maps onto more than one SDK attribute.
type multiWireField interface {
	wireNames() []string
}

// fieldWireNames is every SDK attribute a field maps.
func fieldWireNames[M any, S any](field Field[M, S]) []string {
	if multi, ok := any(field).(multiWireField); ok {
		return multi.wireNames()
	}
	return []string{field.WireName()}
}

// jsonOffsets maps each SDK struct field's address to its json name.
//
// An embedded struct's fields count as the outer one's, as in the encoding.
// Unexported ones are skipped: a descriptor cannot reach them.
func jsonOffsets(sdk any) map[uintptr]string {
	out := map[uintptr]string{}
	value := reflect.ValueOf(sdk).Elem()
	typ := value.Type()
	for i := range typ.NumField() {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "" && field.Anonymous && field.Type.Kind() == reflect.Struct {
			maps.Copy(out, jsonOffsets(value.Field(i).Addr().Interface()))
		}
		if tag == "" || tag == "-" {
			continue
		}
		if comma := strings.IndexByte(tag, ','); comma >= 0 {
			tag = tag[:comma]
		}
		if tag == "" {
			continue
		}
		out[value.Field(i).Addr().Pointer()] = tag
	}
	return out
}
