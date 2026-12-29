package resourcekit

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// DerivedElide is the Elide the generated schema implies for one attribute:
// what cmd/descriptor-emitter writes into a generated descriptor. The second
// result is false when the schema declares neither an attribute nor a block of
// this name, in which case the first is meaningless.
//
// elidesTheEmptyString is field-kind-specific: string kinds elide the
// literal "", but DurationPtrField elides the number 0 (a value GoDuration
// holds happily as "0s"), so asking a validator about "" would ask the
// wrong question for it.
func DerivedElide(built schema.Schema, name string, elidesTheEmptyString bool) (ElideZero, bool) {
	attribute, ok := built.Attributes[name]
	if !ok {
		// A block is implicitly optional and can never be Computed, so the
		// rule that applies is the Optional-and-not-Computed one: NullZero,
		// since an absent block is an absence, not a configured empty.
		if _, isBlock := built.Blocks[name]; isBlock {
			return NullZero, true
		}
		return KeepZero, false
	}
	// Required and Computed-only keep the zero (config always supplies it,
	// or it must round-trip as given). Optional-not-Computed nulls it.
	// Optional+Computed keeps it unless the zero is a value none of the
	// attribute's own validators would accept -- unless a schema default is
	// itself that zero, since a default outranks the validator that rejects
	// it (validators run against config, defaults land in the plan, and the
	// two can disagree).
	switch {
	case attribute.IsRequired():
		return KeepZero, true
	case attribute.IsOptional() && !attribute.IsComputed():
		return NullZero, true
	case attribute.IsOptional() && attribute.IsComputed() &&
		zeroIsRejected(built, attribute, elidesTheEmptyString) &&
		!zeroIsTheDefault(attribute):
		return NullZero, true
	}
	return KeepZero, true
}

// zeroIsRejected runs the attribute's validators against "" rather than
// inspecting them: OneOf's permitted set is an unexported field of another
// module, but ValidateString is the one part of a validator promised to keep
// working, and running it also catches LengthAtLeast and a regex, not just
// OneOf.
func zeroIsRejected(built schema.Schema, attribute schema.Attribute, elidedZeroIsTheEmptyString bool) bool {
	stringAttribute, ok := attribute.(schema.StringAttribute)
	if !ok {
		return false
	}
	// A custom type is asked about its own "" (ValidateAttribute), not the
	// attribute's validators: elide only ever elides the literal string "",
	// never a semantic zero, so the type's own opinion of "" is the right
	// question, not a probe of numeric-looking validators.
	if stringAttribute.CustomType != nil {
		return elidedZeroIsTheEmptyString && customTypeRejectsEmpty(stringAttribute.CustomType)
	}
	ctx := context.Background()
	// A cross-attribute validator (ConflictsWith, AlsoRequires) path-matches
	// against req.Config before deciding it has nothing to say about the
	// value, and the framework dereferences the Config's schema to do it --
	// a request carrying no Config panics instead of answering. A null
	// config over the surface's own schema gives those validators the state
	// this probe means anyway: every other attribute unset, so the question
	// stays "is a bare \"\" rejected on its own".
	nullConfig := tfsdk.Config{
		Schema: built,
		Raw:    tftypes.NewValue(built.Type().TerraformType(ctx), nil),
	}
	for _, v := range stringAttribute.Validators {
		response := &validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{
			Path:        path.Root("probe"),
			Config:      nullConfig,
			ConfigValue: types.StringValue(""),
		}, response)
		if response.Diagnostics.HasError() {
			return true
		}
	}
	return false
}

// zeroIsTheDefault reports whether the attribute's schema default IS the zero
// value. It asks the default for its value rather than inspecting its type,
// for the same reason zeroIsRejected runs validators: the default's own type
// is another module's unexported struct.
func zeroIsTheDefault(attribute schema.Attribute) bool {
	stringAttribute, ok := attribute.(schema.StringAttribute)
	if !ok || stringAttribute.Default == nil {
		return false
	}
	response := &defaults.StringResponse{}
	stringAttribute.Default.DefaultString(
		context.Background(), defaults.StringRequest{Path: path.Root("probe")}, response)
	return !response.PlanValue.IsNull() && !response.PlanValue.IsUnknown() &&
		response.PlanValue.ValueString() == ""
}

// customTypeRejectsEmpty asks a custom string type whether it accepts "" as a
// value, by constructing it and running the type's own validation --
// authoritative in a way the attribute's config validators aren't, since
// ToModel writes the constructed value into state and a type that refuses it
// fails every read carrying it.
func customTypeRejectsEmpty(customType basetypes.StringTypable) bool {
	ctx := context.Background()
	value, diags := customType.ValueFromString(ctx, basetypes.NewStringValue(""))
	if diags.HasError() {
		return false
	}
	validatable, ok := value.(xattr.ValidateableAttribute)
	if !ok {
		return false
	}
	response := &xattr.ValidateAttributeResponse{}
	validatable.ValidateAttribute(ctx, xattr.ValidateAttributeRequest{
		Path: path.Root("probe"),
	}, response)
	return response.Diagnostics.HasError()
}
