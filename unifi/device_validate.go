package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// ValidateConfig warns about tagged_networkconf_ids, which has no effect. It is
// no error, as configurations that set it apply today.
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
}

func validateDevicePorts(ctx context.Context, model deviceKitModel) diag.Diagnostics {
	if !known(model.PortOverride) {
		return nil
	}
	var ports []portOverrideModel
	diags := model.PortOverride.ElementsAs(ctx, &ports, false)
	for _, port := range ports {
		if known(port.TaggedNetworkIDs) && len(port.TaggedNetworkIDs.Elements()) > 0 {
			diags.AddAttributeWarning(path.Root("port_override"), "tagged_networkconf_ids Has No Effect",
				"UniFi Network does not store tagged_networkconf_ids on a port override, so the provider does "+
					"not send it. To choose a port's tagged networks, set tagged_networkconf_ids on a "+
					"unifi_port_profile and name that profile in port_profile_id.")
		}
	}
	return diags
}

// The framework calls ValidateConfig only on a type that satisfies this.
var _ resource.ResourceWithValidateConfig = &deviceKitResource{}
