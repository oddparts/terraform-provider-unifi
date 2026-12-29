package resourcekit

import (
	"context"
	"fmt"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	ui "oddparts.dev/go-unifi/unifi"
)

// NotServedSummary is the summary of every diagnostic about a surface whose
// collection the connected controller no longer serves.
const NotServedSummary = "Object Type Removed in UniFi Network 11"

// successors says what replaces a surface whose collection a release stopped
// serving, keyed as ui.NotServed is. Which collections are gone is measured
// and lives in the SDK; what replaces them is not, so it lives here. A type
// with no entry has no replacement in this provider, and the diagnostic says
// so rather than guessing.
var successors = map[string]string{
	"FirewallRule": "Use unifi_firewall_policy instead.",
	// The SDK records AP groups as how a WLAN is scoped since Network 6
	// dropped WLAN.WLANGroupID.
	"WLANGroup": "WLANs are scoped by AP group instead: use unifi_ap_group " +
		"with unifi_wlan's ap_group_ids.",
}

// NotServedDetail says why a controller at version no longer serves the
// collection behind sdkType, naming the replacement, or returns "" while it
// does. An unreadable version keeps the pre-11 behaviour: the same rule
// ControllerVersion documents.
func NotServedDetail(subject, sdkType, version string) string {
	gone, ok := ui.NotServed[sdkType]
	if !ok {
		return ""
	}
	major := controllerMajor(version)
	if major == 0 || major < controllerMajor(gone.Release) {
		return ""
	}
	successor, ok := successors[sdkType]
	if !ok {
		successor = "This provider has no replacement for it."
	}
	return fmt.Sprintf("UniFi Network %d removed the %s object type: the controller "+
		"(version %s) no longer serves it, so the provider cannot create, read or "+
		"update one. %s",
		controllerMajor(gone.Release), subject, version, successor)
}

// RemovedOn is NotServedDetail for this surface.
func (r *Resource[M, S]) RemovedOn(version string) string {
	return NotServedDetail(r.Spec.Subject, reflect.TypeFor[S]().Name(), version)
}

// removed is RemovedOn for the connected controller.
func (r *Resource[M, S]) removed() string {
	if r.ControllerVersion == nil {
		return ""
	}
	return r.RemovedOn(r.ControllerVersion())
}

// removedHowToLeave is what every refusal adds, so that blocking the plan
// never traps someone who only wants the resource gone.
const removedHowToLeave = " Remove the resource from the configuration: the next " +
	"plan drops it from state without contacting the controller."

// ModifyPlan refuses any plan that keeps a removed surface in configuration.
// A destroy plan passes: Read and Delete let the state go instead.
func (r *Resource[M, S]) ModifyPlan(
	_ context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	defer KeepPriorWhenUnchanged(req, resp)
	if req.Plan.Raw.IsNull() {
		return
	}
	if detail := r.removed(); detail != "" {
		resp.Diagnostics.AddError(NotServedSummary, detail+removedHowToLeave)
	}
}

// forgetRemoved is Read's and Delete's answer on a controller that no longer
// serves the collection: state from before the upgrade is released without a
// request, since what the endpoint would do with one was never measured.
func (r *Resource[M, S]) forgetRemoved() (string, bool) {
	detail := r.removed()
	if detail == "" {
		return "", false
	}
	return detail + " The provider removed it from state and changed nothing on " +
		"the controller; whatever the Network 11 upgrade did with the object stays as it is.", true
}
