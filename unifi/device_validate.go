package unifi

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ValidateConfig refuses ports, outlets and radios that cannot be told apart, and
// warns about tagged_networkconf_ids, which has no effect. That one is no
// error, as configurations that set it apply today.
func (r *deviceKitResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var model deviceKitModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateDevicePorts(ctx, model)...)
	resp.Diagnostics.Append(validateDeviceOutlets(model)...)
	resp.Diagnostics.Append(validateDeviceRadios(model)...)
}

func validateDevicePorts(ctx context.Context, model deviceKitModel) diag.Diagnostics {
	if !known(model.PortOverride) {
		return nil
	}
	var ports []portOverrideModel
	diags := model.PortOverride.ElementsAs(ctx, &ports, false)
	seen := map[int64]bool{}
	for _, port := range ports {
		if index := port.Index.ValueInt64(); known(port.Index) {
			if seen[index] {
				diags.AddAttributeError(path.Root("port_override"), "Port Declared Twice",
					fmt.Sprintf("Two port_override blocks have index = %d. Put the port's settings in one block.", index))
			}
			seen[index] = true
		}
		if known(port.TaggedNetworkIDs) && len(port.TaggedNetworkIDs.Elements()) > 0 {
			diags.AddAttributeWarning(path.Root("port_override"), "tagged_networkconf_ids Has No Effect",
				"UniFi Network does not store tagged_networkconf_ids on a port override, so the provider does "+
					"not send it. To choose a port's tagged networks, set tagged_networkconf_ids on a "+
					"unifi_port_profile and name that profile in port_profile_id.")
		}
	}
	return diags
}

func validateDeviceOutlets(model deviceKitModel) diag.Diagnostics {
	if !known(model.OutletOverrides) {
		return nil
	}
	var diags diag.Diagnostics
	seen := map[int64]bool{}
	for i, element := range model.OutletOverrides.Elements() {
		outlet, _ := element.(types.Object)
		index, _ := outlet.Attributes()["index"].(types.Int64)
		if !known(index) {
			continue
		}
		if seen[index.ValueInt64()] {
			diags.AddAttributeError(path.Root("outlet_overrides").AtListIndex(i), "Outlet Declared Twice",
				fmt.Sprintf("Two outlet_overrides entries have index = %d. Put the outlet's settings in one entry.",
					index.ValueInt64()))
		}
		seen[index.ValueInt64()] = true
	}
	return diags
}

func validateDeviceRadios(model deviceKitModel) diag.Diagnostics {
	if !known(model.RadioTable) {
		return nil
	}
	var diags diag.Diagnostics
	seen := map[string]bool{}
	for i, element := range model.RadioTable.Elements() {
		radio, _ := element.(types.Object)
		value, _ := radio.Attributes()["name"].(types.String)
		if radio.IsUnknown() || value.IsUnknown() {
			continue
		}
		at, name := path.Root("radio_table").AtListIndex(i), value.ValueString()
		switch {
		case name == "":
			diags.AddAttributeError(at, "Radio Without A Name",
				"The name says which radio of the device the settings are for, such as \"wifi0\". "+
					"After an import, the names are in state under radio_table.")
		case seen[name]:
			diags.AddAttributeError(at, "Radio Declared Twice",
				fmt.Sprintf("Two radio_table entries have name = %q. Put the radio's settings in one entry.", name))
		}
		seen[name] = true
	}
	return diags
}

// The framework calls ValidateConfig only on a type that satisfies this.
var _ resource.ResourceWithValidateConfig = &deviceKitResource{}
