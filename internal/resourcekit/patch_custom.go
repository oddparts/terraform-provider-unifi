package resourcekit

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
)

// CustomField is a mapping no other kind expresses: one attribute over several
// members, a member derived from other attributes, or an answer that has to be
// read against what is already known.
type CustomField[M, S, P any] struct {
	Wires []string
	// Write sets members of p, and leaves unset whatever the change does not
	// touch. Use c.Plan to decide whether to write and c.Next for the value.
	Write func(ctx context.Context, c Change[M], p *P) diag.Diagnostics
	// Read sets the model's attributes; nil for members nothing reads back.
	Read func(ctx context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics
}

func (f CustomField[M, S, P]) wireNames() []string { return f.Wires }

func (f CustomField[M, S, P]) WireName() string {
	if len(f.Wires) == 0 {
		return ""
	}
	return f.Wires[0]
}

func (f CustomField[M, S, P]) Apply(ctx context.Context, c Change[M], p *P) diag.Diagnostics {
	if f.Write == nil {
		return nil
	}
	return f.Write(ctx, c, p)
}

func (f CustomField[M, S, P]) receive(ctx context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics {
	if f.Read == nil {
		return nil
	}
	return f.Read(ctx, sdk, in, model)
}

func (f CustomField[M, S, P]) ToModel(ctx context.Context, sdk *S, model *M) diag.Diagnostics {
	return f.receive(ctx, sdk, Received[M]{}, model)
}

func (f CustomField[M, S, P]) ToSDK(context.Context, *M, *S) diag.Diagnostics { return nil }
func (f CustomField[M, S, P]) SetInPlan(*M) bool                              { return false }
func (f CustomField[M, S, P]) CopyPlanToState(*M, *M)                         {}

// SecretField is a secret with a plain attribute and a write-only one. State
// holds the plain value only while the plain attribute is in use.
type SecretField[M, S, P any] struct {
	Wire      string
	Model     func(*M) *types.String
	WriteOnly func(*M) *types.String
	SDK       func(*S) *string
	Patch     func(*P) *ui.Opt[string]
	// InUse says the object uses the secret at all; nil means always. An
	// import leaves out a secret that is merely left over.
	InUse func(*S) bool
}

func (f SecretField[M, S, P]) WireName() string { return f.Wire }

// Apply writes the configured value on every write. The write-only one cannot
// be compared, so nothing says whether the controller already holds it.
func (f SecretField[M, S, P]) Apply(_ context.Context, c Change[M], p *P) diag.Diagnostics {
	value := *f.Model(c.Plan)
	if writeOnly := *f.WriteOnly(c.Config); writeOnly.ValueString() != "" {
		value = writeOnly
	}
	if value.ValueString() != "" {
		*f.Patch(p) = ui.Set(value.ValueString())
	}
	return nil
}

// receive tells apart the reasons a secret is missing from an answer: one the
// object does not use is gone, and any other was withheld from a view-only
// login, so the known value stands.
func (f SecretField[M, S, P]) receive(_ context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics {
	known, held := *f.Model(&in.Known), *f.SDK(sdk)
	inUse := f.InUse == nil || f.InUse(sdk)
	*f.Model(model), *f.WriteOnly(model) = types.StringNull(), types.StringNull()
	switch {
	case known.IsNull() && (!in.Imported || !inUse):
	case held != "":
		*f.Model(model) = types.StringValue(held)
	case inUse || in.Written:
		*f.Model(model) = known
	}
	return nil
}

func (f SecretField[M, S, P]) ToModel(ctx context.Context, sdk *S, model *M) diag.Diagnostics {
	return f.receive(ctx, sdk, Received[M]{}, model)
}

// readsWithheld names the attribute keepWithheldSecrets must leave alone.
func (f SecretField[M, S, P]) readsWithheld(model *M) any { return f.Model(model) }

func (f SecretField[M, S, P]) member(p any) any {
	if p, ok := p.(*P); ok {
		return f.Patch(p)
	}
	return nil
}

func (f SecretField[M, S, P]) ToSDK(context.Context, *M, *S) diag.Diagnostics { return nil }
func (f SecretField[M, S, P]) SetInPlan(*M) bool                              { return false }
func (f SecretField[M, S, P]) CopyPlanToState(*M, *M)                         {}

// SecretPtrField is a SecretField over an SDK pointer.
type SecretPtrField[M, S, P any] struct {
	Wire      string
	Model     func(*M) *types.String
	WriteOnly func(*M) *types.String
	SDK       func(*S) **string
	Patch     func(*P) *ui.Opt[string]
	InUse     func(*S) bool
}

func (f SecretPtrField[M, S, P]) field() SecretField[M, S, P] {
	return SecretField[M, S, P]{
		Wire: f.Wire, Model: f.Model, WriteOnly: f.WriteOnly, Patch: f.Patch, InUse: f.InUse,
		SDK: func(s *S) *string {
			if held := *f.SDK(s); held != nil {
				return held
			}
			return new(string)
		},
	}
}

func (f SecretPtrField[M, S, P]) WireName() string { return f.Wire }

func (f SecretPtrField[M, S, P]) Apply(ctx context.Context, c Change[M], p *P) diag.Diagnostics {
	return f.field().Apply(ctx, c, p)
}

func (f SecretPtrField[M, S, P]) receive(ctx context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics {
	return f.field().receive(ctx, sdk, in, model)
}

func (f SecretPtrField[M, S, P]) ToModel(ctx context.Context, sdk *S, model *M) diag.Diagnostics {
	return f.field().ToModel(ctx, sdk, model)
}

func (f SecretPtrField[M, S, P]) readsWithheld(model *M) any { return f.Model(model) }

func (f SecretPtrField[M, S, P]) member(p any) any                               { return f.field().member(p) }
func (f SecretPtrField[M, S, P]) ToSDK(context.Context, *M, *S) diag.Diagnostics { return nil }
func (f SecretPtrField[M, S, P]) SetInPlan(*M) bool                              { return false }
func (f SecretPtrField[M, S, P]) CopyPlanToState(*M, *M)                         {}

// Extend runs more after a patched field: write to fill in a member the field
// left unset, read to correct what it decoded. Either may be nil.
func Extend[M, S, P any](
	field PatchField[M, S, P],
	write func(ctx context.Context, c Change[M], p *P) diag.Diagnostics,
	read func(ctx context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics,
) PatchField[M, S, P] {
	return extended[M, S, P]{PatchField: field, more: CustomField[M, S, P]{Write: write, Read: read}}
}

type extended[M, S, P any] struct {
	PatchField[M, S, P]
	more CustomField[M, S, P]
}

// Inner exposes the wrapped field to the descriptor checks.
func (f extended[M, S, P]) Inner() Field[M, S] { return f.PatchField }

func (f extended[M, S, P]) Apply(ctx context.Context, c Change[M], p *P) diag.Diagnostics {
	diags := f.PatchField.Apply(ctx, c, p)
	diags.Append(f.more.Apply(ctx, c, p)...)
	return diags
}

func (f extended[M, S, P]) receive(ctx context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics {
	diags := f.PatchField.ToModel(ctx, sdk, model)
	diags.Append(f.more.receive(ctx, sdk, in, model)...)
	return diags
}

func (f extended[M, S, P]) ToModel(ctx context.Context, sdk *S, model *M) diag.Diagnostics {
	return f.receive(ctx, sdk, Received[M]{}, model)
}
