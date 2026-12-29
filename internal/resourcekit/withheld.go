package resourcekit

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// keepWithheldSecrets restores the prior value of each Sensitive string a read
// did not get: a controller omits secrets from a view-only login. decided
// lists the secrets a field already settled.
func keepWithheldSecrets(
	ctx context.Context,
	prior tfsdk.State,
	read *tfsdk.State,
	elementKeys map[string][]string,
	clearedWhenEmpty []string,
	decided []string,
) diag.Diagnostics {
	var diags diag.Diagnostics
	raw, err := tftypes.Transform(read.Raw, func(at *tftypes.AttributePath, now tftypes.Value) (tftypes.Value, error) {
		if !now.Type().Is(tftypes.String) || !now.IsKnown() || slices.Contains(decided, dottedPath(at)) {
			return now, nil
		}
		attribute, err := read.Schema.AttributeAtTerraformPath(ctx, at)
		if err != nil || !attribute.IsSensitive() || attribute.IsWriteOnly() {
			return now, nil //nolint:nilerr // a list element is not an attribute, so not a secret
		}
		var value string
		if !now.IsNull() {
			if err := now.As(&value); err != nil || value != "" || slices.Contains(clearedWhenEmpty, dottedPath(at)) {
				return now, err
			}
		}
		kept, err := priorSecret(at, prior.Raw, read.Raw, elementKeys)
		// An unset Optional secret already reads "" for an administrator too.
		if err == nil && kept.IsNull() && !attribute.IsRequired() {
			return now, nil
		}
		return kept, err
	})
	if err != nil {
		diags.AddError("Error Keeping Stored Secrets", DiagErrorText(err))
		return diags
	}
	read.Raw = raw
	return diags
}

// dottedPath is a path's attribute names, without element indexes.
func dottedPath(at *tftypes.AttributePath) string {
	var names []string
	for _, step := range at.Steps() {
		if name, ok := step.(tftypes.AttributeName); ok {
			names = append(names, string(name))
		}
	}
	return strings.Join(names, ".")
}

// priorSecret is what prior held for the string at path at in now, or null.
// List elements are followed by identity, never by position.
func priorSecret(
	at *tftypes.AttributePath, prior, now tftypes.Value, elementKeys map[string][]string,
) (tftypes.Value, error) {
	none := tftypes.NewValue(tftypes.String, nil)
	walked := tftypes.NewAttributePath()
	for _, step := range at.Steps() {
		if prior.IsNull() || !prior.IsKnown() {
			return none, nil
		}
		switch step := step.(type) {
		case tftypes.AttributeName:
			walked = walked.WithAttributeName(string(step))
			var was, is map[string]tftypes.Value
			if err := prior.As(&was); err != nil {
				return none, err
			}
			if err := now.As(&is); err != nil {
				return none, err
			}
			prior, now = was[string(step)], is[string(step)]
		case tftypes.ElementKeyInt:
			var was, is []tftypes.Value
			if err := prior.As(&was); err != nil {
				return none, err
			}
			if err := now.As(&is); err != nil {
				return none, err
			}
			keys := elementKeys[dottedPath(walked)]
			now = is[step]
			want := identity(now, keys)
			same := func(element tftypes.Value) bool { return identity(element, keys) != want }
			// As hands out the value's own slice, so filter copies.
			was = slices.DeleteFunc(slices.Clone(was), same)
			// An identity shared on either side cannot say whose secret is whose.
			if want == "" || len(was) != 1 || len(slices.DeleteFunc(slices.Clone(is), same)) != 1 {
				return none, nil
			}
			prior = was[0]
		default:
			return none, nil
		}
	}
	if !prior.IsKnown() {
		return none, nil
	}
	return prior, nil
}

// identity renders an element's key members, or "" when it has none.
func identity(element tftypes.Value, keys []string) string {
	var members map[string]tftypes.Value
	if len(keys) == 0 || element.As(&members) != nil || members[keys[0]].IsNull() {
		return ""
	}
	var id []string
	for _, key := range keys {
		id = append(id, members[key].String())
	}
	return strings.Join(id, "\x00")
}
