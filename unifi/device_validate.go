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
// ports whose tagged VLAN settings contradict each other.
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
		if err := validatePortTaggedNetworks(port); err != nil {
			diags.AddAttributeError(path.Root("port_override"), "Conflicting Port VLAN Settings",
				fmt.Sprintf("port_override index %d: %s.", port.Index.ValueInt64(), err))
		}
	}
	return diags
}

// validatePortTaggedNetworks applies unifi_port_profile's rules to one port.
func validatePortTaggedNetworks(port portOverrideModel) error {
	if port.TaggedNetworkIDs.IsNull() {
		return nil
	}
	excluded := !port.ExcludedNetworkIDs.IsNull()
	// An unknown list may yet be empty, so only the other list can be judged.
	if port.TaggedNetworkIDs.IsUnknown() && !excluded {
		return nil
	}
	mode, err := resolvePortProfileVLANMode(
		true, len(port.TaggedNetworkIDs.Elements()), excluded, port.TaggedVLANMgmt.ValueString())
	if err != nil {
		return err
	}
	_, err = resolvePortProfileForward(mode, port.Forward.ValueString())
	return err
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
		if dfs, _ := radio.Attributes()["dfs"].(types.Bool); known(dfs) {
			diags.AddAttributeWarning(at.AtName("dfs"), "dfs Has No Effect",
				"UniFi Network discards dfs on a radio, so the provider does not send it. State keeps the "+
					"configured value, whatever the radio does.")
		}
	}
	return diags
}

// The framework calls ValidateConfig only on a type that satisfies this.
var _ resource.ResourceWithValidateConfig = &deviceKitResource{}
