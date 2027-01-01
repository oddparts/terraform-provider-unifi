package resourcekit

// State written by another build, or by ubiquiti-community/unifi, is read by
// keeping what fits this schema and letting the refresh fill in the rest.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// StateUpgraders fills every version below built.Version that own lacks.
// rewrite, if set, moves renamed values and must leave our own shape alone.
func StateUpgraders(
	ctx context.Context,
	built schema.Schema,
	own map[int64]resource.StateUpgrader,
	rewrite func(map[string]any),
) map[int64]resource.StateUpgrader {
	typ := built.Type().TerraformType(ctx)
	all := map[int64]resource.StateUpgrader{}
	for version := range built.Version {
		if upgrader, ok := own[version]; ok {
			all[version] = upgrader
			continue
		}
		all[version] = RawStateUpgrader(typ, "Failed to upgrade state", rewrite)
	}
	return all
}

// RawStateUpgrader returns a StateUpgrader that upgrades non-nil raw state
// against typ using rewrite and reports any failure under summary.
func RawStateUpgrader(
	typ tftypes.Type,
	summary string,
	rewrite func(map[string]any),
) resource.StateUpgrader {
	return resource.StateUpgrader{StateUpgrader: func(
		_ context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse,
	) {
		if req.RawState == nil {
			return
		}
		value, err := UpgradeRawState(typ, req.RawState.JSON, rewrite)
		if err != nil {
			resp.Diagnostics.AddError(summary, DiagErrorText(err))
			return
		}
		resp.DynamicValue = value
	}}
}

// UpgradeRawState reads state JSON of any shape as typ: attributes and nested
// members typ has, where the value fits, and null everywhere else.
func UpgradeRawState(typ tftypes.Type, raw []byte, rewrite func(map[string]any)) (*tfprotov6.DynamicValue, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var state map[string]any
	if err := decoder.Decode(&state); err != nil {
		return nil, fmt.Errorf("decoding prior state: %w", err)
	}
	if rewrite != nil {
		rewrite(state)
	}
	fitted, err := json.Marshal(fit(state, typ))
	if err != nil {
		return nil, fmt.Errorf("encoding upgraded state: %w", err)
	}
	value, err := tftypes.ValueFromJSONWithOpts(fitted, typ, tftypes.ValueFromJSONOpts{})
	if err != nil {
		return nil, fmt.Errorf("building upgraded value: %w", err)
	}
	dynamic, err := tfprotov6.NewDynamicValue(typ, value)
	if err != nil {
		return nil, fmt.Errorf("encoding upgraded value: %w", err)
	}
	return &dynamic, nil
}

func fit(value any, typ tftypes.Type) any {
	switch t := typ.(type) {
	case tftypes.Object:
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		out := make(map[string]any, len(t.AttributeTypes))
		for name, member := range t.AttributeTypes {
			out[name] = fit(object[name], member)
		}
		return out
	case tftypes.List:
		return fitElements(value, t.ElementType)
	case tftypes.Set:
		return fitElements(value, t.ElementType)
	case tftypes.Map:
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		out := make(map[string]any, len(object))
		for key, member := range object {
			out[key] = fit(member, t.ElementType)
		}
		return out
	}
	switch value.(type) {
	case string:
		if typ.Is(tftypes.String) {
			return value
		}
	case json.Number:
		if typ.Is(tftypes.Number) {
			return value
		}
	case bool:
		if typ.Is(tftypes.Bool) {
			return value
		}
	}
	return nil
}

// fitElements drops an element that does not fit rather than keep a null one.
func fitElements(value any, element tftypes.Type) any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := []any{}
	for _, member := range list {
		if fitted := fit(member, element); fitted != nil {
			out = append(out, fitted)
		}
	}
	return out
}

// IdentityUpgraders keeps, from any older identity, the attributes the current
// one has. With none, the next read derives the identity from state.
func IdentityUpgraders(version int64) map[int64]resource.IdentityUpgrader {
	all := map[int64]resource.IdentityUpgrader{}
	for prior := range version {
		all[prior] = resource.IdentityUpgrader{IdentityUpgrader: upgradeIdentity}
	}
	return all
}

func upgradeIdentity(
	ctx context.Context, req resource.UpgradeIdentityRequest, resp *resource.UpgradeIdentityResponse,
) {
	prior := map[string]any{}
	// Terraform also asks when the state stored no identity at all.
	if req.RawIdentity != nil && len(req.RawIdentity.JSON) > 0 {
		if err := json.Unmarshal(req.RawIdentity.JSON, &prior); err != nil {
			resp.Diagnostics.AddError("Failed to upgrade resource identity", DiagErrorText(err))
			return
		}
	}
	typ, ok := resp.Identity.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		resp.Diagnostics.AddError("Failed to upgrade resource identity", "The identity schema is not an object.")
		return
	}
	values := map[string]tftypes.Value{}
	for name, member := range typ.AttributeTypes {
		var value any
		if s, ok := prior[name].(string); ok && s != "" {
			value = s
		}
		values[name] = tftypes.NewValue(member, value)
	}
	resp.Identity.Raw = tftypes.NewValue(typ, values)
}
