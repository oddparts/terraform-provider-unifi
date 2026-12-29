package unifi

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type wanSlaKitResource struct {
	resourcekit.Resource[wanSlaKitModel, ui.WANSLA]
}

var (
	_ resource.Resource                     = &wanSlaKitResource{}
	_ resource.ResourceWithImportState      = &wanSlaKitResource{}
	_ resource.ResourceWithIdentity         = &wanSlaKitResource{}
	_ resource.ResourceWithConfigValidators = &wanSlaKitResource{}
	_ list.ListResource                     = &wanSlaKitResource{}
	_ list.ListResourceWithConfigure        = &wanSlaKitResource{}
)

func newWanSlaKitResource() *wanSlaKitResource {
	r := &wanSlaKitResource{}
	r.Spec = wanSlaKitSpec()
	r.SchemaSpec = wanSlaKitSchema()
	r.ListSurface = wanSlaKitList()
	return r
}

func NewWanSlaResource() resource.Resource { return newWanSlaKitResource() }

func NewWanSlaListResource() list.ListResource { return newWanSlaKitResource() }

func (r *wanSlaKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = wanSlaKitBackend(client.ApiClient)
	r.Spec.Patch = wanSlaPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

func (r *wanSlaKitResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{wanSlaConfigValidator{}}
}

// wanSlaMaxMonitors is where the controller answers
// api.err.WanMonitorCountExceededException.
const wanSlaMaxMonitors = 10

// wanSlaConfigValidator refuses at plan time what the controller refuses: the
// EmptyWanMonitor, WanMonitorCountExceeded, InvalidDownMonitorThreshold,
// DuplicateMonitorTarget and InvalidTimePeriod exceptions under api.err.
type wanSlaConfigValidator struct{}

func (wanSlaConfigValidator) Description(context.Context) string {
	return "the monitors must differ, and their number, threshold and time periods must fit together"
}

func (v wanSlaConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (wanSlaConfigValidator) ValidateResource(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var health types.String
	var down types.Int64
	var monitors types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("monitor_health_type"), &health)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("monitor_down_threshold"), &down)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("monitors"), &monitors)...)
	if monitors.IsNull() || monitors.IsUnknown() {
		return
	}
	at, elements := path.Root("monitors"), monitors.Elements()
	count := len(elements)
	if count == 0 || count > wanSlaMaxMonitors {
		resp.Diagnostics.AddAttributeError(at, "Wrong Number Of Monitors",
			fmt.Sprintf("A profile has 1 to %d monitors, not %d.", wanSlaMaxMonitors, count))
	}
	if health.ValueString() == "CUSTOM" && !down.IsUnknown() &&
		(down.IsNull() || down.ValueInt64() < 1 || down.ValueInt64() > int64(count)) {
		resp.Diagnostics.AddAttributeError(path.Root("monitor_down_threshold"), "Wrong Monitor Threshold",
			fmt.Sprintf("monitor_health_type CUSTOM needs a monitor_down_threshold from 1 to the number of monitors, %d.", count))
	}

	seen := map[string]bool{}
	for i, element := range elements {
		var m wanSlaMonitorsModel
		var alert wanSlaMonitorsAlertModel
		object, ok := element.(types.Object)
		if !ok || object.IsNull() || object.IsUnknown() {
			continue
		}
		resp.Diagnostics.Append(object.As(ctx, &m, basetypes.ObjectAsOptions{})...)
		if isSet(m.Alert) {
			resp.Diagnostics.Append(m.Alert.As(ctx, &alert, basetypes.ObjectAsOptions{})...)
		}
		if isSet(m.Type) && isSet(m.Target) {
			key := m.Type.ValueString() + " " + m.Target.ValueString()
			if seen[key] {
				resp.Diagnostics.AddAttributeError(at.AtListIndex(i).AtName("target"), "Duplicate Monitor",
					"Another "+m.Type.ValueString()+" monitor already probes "+m.Target.ValueString()+".")
			}
			seen[key] = true
		}
		if !isSet(m.Interval) || !isSet(m.TimePeriod) || m.Alert.IsUnknown() || alert.LatencyThreshold.IsUnknown() {
			continue
		}
		// The latency counts in whole seconds, rounded up.
		least := 2*m.Interval.ValueInt64() + (alert.LatencyThreshold.ValueInt64()+999)/1000
		if m.TimePeriod.ValueInt64() <= least {
			resp.Diagnostics.AddAttributeError(at.AtListIndex(i).AtName("time_period"), "Time Period Too Short",
				fmt.Sprintf("time_period must be more than %d seconds: twice interval plus latency_threshold.", least))
		}
	}
}
