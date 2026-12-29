package planmodifiers

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// FalseWhenTimeRangeSet plans false for an all-day flag the configuration
// leaves out beside a time range, which the controller ignores while it is on.
type FalseWhenTimeRangeSet struct{}

func (FalseWhenTimeRangeSet) Description(_ context.Context) string {
	return "Plans false when the configuration sets time_range_start and leaves this out."
}

func (m FalseWhenTimeRangeSet) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (FalseWhenTimeRangeSet) PlanModifyBool(
	ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse,
) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var start types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, req.Path.ParentPath().AtName("time_range_start"), &start)...)
	if !start.IsNull() {
		resp.PlanValue = types.BoolValue(false)
	}
}
