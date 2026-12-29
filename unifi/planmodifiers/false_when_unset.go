package planmodifiers

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// FalseWhenUnset plans false for a flag the configuration leaves out, so that
// removing a true flag turns it off and an imported false plans no change.
type FalseWhenUnset struct{}

func (FalseWhenUnset) Description(_ context.Context) string {
	return "Plans false when the configuration leaves the value out."
}

func (m FalseWhenUnset) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (FalseWhenUnset) PlanModifyBool(
	_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse,
) {
	if req.ConfigValue.IsNull() {
		resp.PlanValue = types.BoolValue(false)
	}
}
