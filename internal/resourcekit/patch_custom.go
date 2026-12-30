package resourcekit

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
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

// SecretField is a secret with a plain attribute and a write-only one. State
// holds the plain value only while the plain attribute is in use.
type SecretField[M, S, P any] struct {
	Wire      string
	Model     func(*M) *types.String
	WriteOnly func(*M) *types.String
	SDK       func(*S) **string
	Patch     func(*P) *ui.Opt[string]
	// Version is the counter that goes with the write-only attribute.
	Version func(*M) *types.Int64
	// InUse says the object uses the secret at all; nil means always. An
	// import leaves out a secret that is merely left over.
	InUse func(*S) bool
	// Needs is InUse for the model: an update that starts using the secret
	// has to send it.
	Needs func(*M) bool
}

func (f SecretField[M, S, P]) WireName() string { return f.Wire }

// Apply writes the plain value as any other, and the write-only one when
// RotatesWriteOnly says so.
func (f SecretField[M, S, P]) Apply(_ context.Context, c Change[M], p *P) diag.Diagnostics {
	value := *f.Model(c.Plan)
	if writeOnly := *f.WriteOnly(c.Config); writeOnly.ValueString() != "" {
		starts := c.Prior != nil && f.Needs != nil && f.Needs(c.Next) && !f.Needs(c.Prior)
		if c.Prior != nil && !starts &&
			!RotatesWriteOnly(value, *f.Model(c.Prior), *f.Version(c.Next), *f.Version(c.Prior)) {
			return UnsentWriteOnly(f.Wire, *f.Version(c.Next))
		}
		value = writeOnly
	}
	if value.ValueString() != "" {
		*f.Patch(p) = ui.Set(value.ValueString())
	}
	return nil
}

// RotatesWriteOnly reports an update that has to send a write-only secret. It
// cannot be compared, and sending one that did not change would undo a change
// made on the controller, so it takes a new version or a plain value given up
// for the write-only one.
func RotatesWriteOnly(plain, plainBefore types.String, version, versionBefore types.Int64) bool {
	return !version.IsNull() && !version.Equal(versionBefore) ||
		plain.IsNull() && !plainBefore.IsNull()
}

// emptyWriteOnly refuses an empty write-only value, which can be known only
// during the apply. Nothing would be sent, and its version would be used up.
func emptyWriteOnly(ctx context.Context, config tfsdk.Config) diag.Diagnostics {
	var diags diag.Diagnostics
	err := tftypes.Walk(config.Raw, func(at *tftypes.AttributePath, value tftypes.Value) (bool, error) {
		if !value.Type().Is(tftypes.String) || !value.Equal(tftypes.NewValue(tftypes.String, "")) {
			return true, nil
		}
		attribute, err := config.Schema.AttributeAtTerraformPath(ctx, at)
		if err == nil && attribute.IsWriteOnly() {
			diags.AddError("Empty Write-Only Value", dottedPath(at)+" is empty, so nothing was sent and the old "+
				"value stays in use. Give it a value, or leave it out or null.")
		}
		return true, nil // an element of a list has no attribute of its own
	})
	if err != nil {
		diags.AddError("Error Reading The Configuration", err.Error())
	}
	return diags
}

// UnsentWriteOnly warns that a write-only secret without a version stayed
// home, as a changed one looks the same.
func UnsentWriteOnly(name string, version types.Int64) diag.Diagnostics {
	if !version.IsNull() {
		return nil
	}
	return diag.Diagnostics{diag.NewWarningDiagnostic("Write-Only Secret Not Sent",
		"This update did not send the write-only value for "+name+": Terraform cannot tell whether it changed, and "+
			"sending it could undo a change made on the controller. To send a new value, set its _wo_version "+
			"attribute, and change that with every rotation.")}
}

// receive tells apart the reasons a secret is missing from an answer: one the
// object does not use is gone, and any other was withheld from a view-only
// login, so the known value stands.
func (f SecretField[M, S, P]) receive(_ context.Context, sdk *S, in Received[M], model *M) diag.Diagnostics {
	known, held := *f.Model(&in.Known), util.OrZero(*f.SDK(sdk))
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
