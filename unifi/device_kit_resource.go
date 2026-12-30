package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	resource_device "oddparts.dev/terraform-provider-unifi/internal/generated/resource_device"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

type deviceKitResource struct {
	resourcekit.Resource[deviceKitModel, ui.Device]
	// api is here for ImportState alone: a MAC handle resolves to the
	// device's id before the kit's routing sees it.
	api *ui.ApiClient
}

var (
	_ resource.Resource                 = &deviceKitResource{}
	_ resource.ResourceWithImportState  = &deviceKitResource{}
	_ resource.ResourceWithIdentity     = &deviceKitResource{}
	_ resource.ResourceWithUpgradeState = &deviceKitResource{}
	_ list.ListResource                 = &deviceKitResource{}
	_ list.ListResourceWithConfigure    = &deviceKitResource{}
)

func newDeviceKitResource() *deviceKitResource {
	r := &deviceKitResource{}
	r.Spec = deviceKitSpec()
	r.SchemaSpec = deviceKitSchema()
	r.ListSurface = deviceKitList()
	return r
}

func NewDeviceFrameworkResource() resource.Resource { return newDeviceKitResource() }

func NewDeviceListResource() list.ListResource { return newDeviceKitResource() }

func deviceKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_device.DeviceResourceSchema,
		Version:  3,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Upgraders: func(
			ctx context.Context, built schema.Schema,
		) map[int64]resource.StateUpgrader {
			schemaType := built.Type().TerraformType(ctx)
			return map[int64]resource.StateUpgrader{
				0: {StateUpgrader: func(
					_ context.Context,
					req resource.UpgradeStateRequest,
					resp *resource.UpgradeStateResponse,
				) {
					if req.RawState == nil {
						return
					}
					dv, err := util.UpgradeDurationRawState(
						schemaType,
						req.RawState.JSON,
						func(state map[string]any) {
							util.SetDurationField(state, "lcm_idle_timeout", time.Second)
							if pos, ok := state["port_override"].([]any); ok {
								for _, p := range pos {
									if pm, ok := p.(map[string]any); ok {
										util.SetDurationField(
											pm, "dot1x_idle_timeout", time.Second,
										)
									}
								}
							}
							dropAssistedRoaming(state)
						},
					)
					if err != nil {
						resp.Diagnostics.AddError(
							"Failed to upgrade device state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}},
				1: {StateUpgrader: func(
					_ context.Context,
					req resource.UpgradeStateRequest,
					resp *resource.UpgradeStateResponse,
				) {
					if req.RawState == nil {
						return
					}
					dv, err := util.UpgradeDurationRawState(
						schemaType, req.RawState.JSON, dropAssistedRoaming,
					)
					if err != nil {
						resp.Diagnostics.AddError(
							"Failed to upgrade device state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}},
				// 2->3: port_override.{excluded,multicast_router,tagged}_networkconf_ids
				// changed from List to Set. A JSON array decodes into either
				// collection, so no field rewrite is needed -- reconcileType
				// (inside UpgradeDurationRawState) reconciles the raw state against
				// schemaType, which is already the current (Set) shape.
				2: {StateUpgrader: func(
					_ context.Context,
					req resource.UpgradeStateRequest,
					resp *resource.UpgradeStateResponse,
				) {
					if req.RawState == nil {
						return
					}
					dv, err := util.UpgradeDurationRawState(
						schemaType, req.RawState.JSON, func(map[string]any) {},
					)
					if err != nil {
						resp.Diagnostics.AddError(
							"Failed to upgrade device state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}},
			}
		},
		IdentityVersion: 2,
	}
}

func deviceKitList() resourcekit.ListSpec[ui.Device] {
	return resourcekit.ListSpec[ui.Device]{
		ConfigSchema: resourcekit.ListSchema("devices", []string{"name", "mac", "model", "type"}),
		DisplayName: func(s *ui.Device) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			if util.OrZero(s.MAC) != "" {
				return util.OrZero(s.MAC)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.Device) string{
			"name":  func(s *ui.Device) string { return util.OrZero(s.Name) },
			"mac":   func(s *ui.Device) string { return util.OrZero(s.MAC) },
			"model": func(s *ui.Device) string { return util.OrZero(s.Model) },
			"type":  func(s *ui.Device) string { return util.OrZero(s.Type) },
		},
	}
}

func (r *deviceKitResource) Schema(
	ctx context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = resource_device.DeviceResourceSchema(ctx)
	// v1: lcm_idle_timeout and port_override.dot1x_idle_timeout changed from
	// Int64 (seconds) to GoDuration strings.
	// v2: radio_table.assisted_roaming_enabled and .assisted_roaming_rssi were
	// removed.
	// v3: port_override.{excluded,multicast_router,tagged}_networkconf_ids
	// changed from List to Set -- they are unordered ID sets, and modelling
	// them as a List meant the controller returning the same IDs in a
	// different order produced a spurious diff.
	// See the upgraders in deviceKitSchema.
	//
	// The released schema describes this surface in plain text, but a
	// generated schema always carries a MarkdownDescription (practitioner-
	// visible), so it's stripped rather than licensed as a change -- same as
	// ap_group and port_profile.
	plainDescriptions(&resp.Schema)
	resp.Schema.Version = 3
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(
		ctx,
		timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	)
}

func (r *deviceKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = deviceKitBackend(client.ApiClient)
	r.Spec.Patch = devicePatchBackend(client.ApiClient, &client.deviceLocks)
	r.Spec.Prefetch = devicePrefetchNetworks(client.ApiClient)
	r.Spec.Rehome = deviceRehome(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
	r.api = client.ApiClient
}

// deviceMACPattern matches a MAC in the forms 0.101.2 accepted: colon- or
// dash-separated, or bare hex. It is checked before the "site:" split, or
// "00:15:..." would parse as site "00".
var deviceMACPattern = regexp.MustCompile(
	`^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$|^([0-9a-fA-F]{2}-){5}[0-9a-fA-F]{2}$|^[0-9a-fA-F]{12}$`)

// ImportState accepts what the kit accepts ("site:id" or "id") plus a MAC or
// "site:MAC". A MAC is the stable handle for a device: Network 11 re-keys
// device ids to UUIDs, and the MAC survives.
func (r *deviceKitResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	site := r.DefaultSite
	identifier := req.ID
	sitePrefix := ""
	if !deviceMACPattern.MatchString(identifier) {
		if before, after, ok := strings.Cut(identifier, ":"); ok && deviceMACPattern.MatchString(after) {
			site, identifier, sitePrefix = before, after, before+":"
		}
	}
	if deviceMACPattern.MatchString(identifier) {
		device, err := r.api.GetDeviceByMAC(ctx, site, identifier)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error Importing Device",
				"Could not find a device with MAC "+identifier+" in site "+site+": "+
					resourcekit.DiagErrorText(err),
			)
			return
		}
		req.ID = sitePrefix + device.ID
	}
	r.Resource.ImportState(ctx, req, resp)
	if !resp.Diagnostics.HasError() && resp.Private != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, devicePortsKey, []byte("true"))...)
	}
}

// ModifyPlan plans no change for a radio_table whose configured values all hold
// already. State can list more radios than the configuration: an import reads
// every one, and a radio left out keeps its settings.
func (r *deviceKitResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	if !req.Plan.Raw.IsNull() && !req.State.Raw.IsNull() {
		var configured, held types.List
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("radio_table"), &configured)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("radio_table"), &held)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if deviceRadiosHold(configured, held) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("radio_table"), held)...)
		}
	}
	r.Resource.ModifyPlan(ctx, req, resp)
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() || resp.Diagnostics.HasError() {
		return
	}
	// Outlets no longer declared are reset. Without this the plan is empty.
	var outlets types.List
	var ports devicePorts
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("outlet_overrides"), &outlets)...)
	resp.Diagnostics.Append(ports.readOutlets(ctx, req.Private)...)
	if outlets.IsNull() && len(ports.outlets) > 0 {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("outlet_overrides"),
			types.ListUnknown(types.ObjectType{AttrTypes: outletOverrideAttrTypes()}))...)
	}
}

func deviceRadiosHold(configured, held types.List) bool {
	if !known(configured) || !known(held) {
		return false
	}
	byName := map[string]map[string]attr.Value{}
	for _, element := range held.Elements() {
		if radio, ok := element.(types.Object); ok {
			byName[radio.Attributes()["name"].String()] = radio.Attributes()
		}
	}
	for _, element := range configured.Elements() {
		radio, ok := element.(types.Object)
		if !ok || radio.IsUnknown() {
			return false
		}
		stored := byName[radio.Attributes()["name"].String()]
		for name, value := range radio.Attributes() {
			if !value.IsNull() && !value.Equal(stored[name]) {
				return false
			}
		}
	}
	return true
}

// Read and Update tell deviceReadPorts whether port_override mirrors the
// controller, and Update records whether it still does.
func (r *deviceKitResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	mirror, diags := req.Private.GetKey(ctx, devicePortsKey)
	resp.Diagnostics.Append(diags...)
	ports := &devicePorts{mirror: len(mirror) > 0}
	resp.Diagnostics.Append(ports.readOutlets(ctx, req.Private)...)
	r.Resource.Read(context.WithValue(ctx, devicePortsContext{}, ports), req, resp)
}

// readOutlets and keepOutlets carry the declared outlets over in private state.
func (p *devicePorts) readOutlets(ctx context.Context, private interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
},
) diag.Diagnostics {
	stored, diags := private.GetKey(ctx, deviceOutletsKey)
	if len(stored) > 0 && json.Unmarshal(stored, &p.outlets) != nil {
		p.outlets = nil
	}
	return diags
}

func (p *devicePorts) keepOutlets(ctx context.Context, private interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
},
) diag.Diagnostics {
	var stored []byte
	if p.outlets != nil {
		stored, _ = json.Marshal(p.outlets)
	}
	held, diags := private.GetKey(ctx, deviceOutletsKey)
	if diags.HasError() || bytes.Equal(held, stored) {
		return diags
	}
	return private.SetKey(ctx, deviceOutletsKey, stored)
}

func (r *deviceKitResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	ports := &devicePorts{}
	r.Resource.Create(context.WithValue(ctx, devicePortsContext{}, ports), req, resp)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(ports.keepOutlets(ctx, resp.Private)...)
	}
}

func (r *deviceKitResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	mirror, diags := req.Private.GetKey(ctx, devicePortsKey)
	resp.Diagnostics.Append(diags...)
	ports := &devicePorts{imported: len(mirror) > 0, prior: &deviceKitModel{}, plan: &deviceKitModel{}}
	resp.Diagnostics.Append(req.State.Get(ctx, ports.prior)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, ports.plan)...)
	if ports.imported && json.Unmarshal(mirror, &ports.applied) != nil {
		ports.applied = nil // only imported so far
	}
	resp.Diagnostics.Append(ports.readOutlets(ctx, req.Private)...)
	r.Resource.Update(context.WithValue(ctx, devicePortsContext{}, ports), req, resp)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(ports.keepOutlets(ctx, resp.Private)...)
	if !ports.imported {
		return
	}
	var applied []byte
	if ports.whole {
		applied, _ = json.Marshal(ports.applied)
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, devicePortsKey, applied)...)
}

// deviceRehome finds a device Network 11 re-keyed by the MAC in state. The
// migration gives every device a UUID _id, keeps no legacy_id, and stops
// answering the old id, but the MAC is unchanged.
func deviceRehome(
	client *ui.ApiClient,
) func(context.Context, string, *deviceKitModel) (*ui.Device, error) {
	return func(ctx context.Context, site string, prior *deviceKitModel) (*ui.Device, error) {
		mac := prior.MAC.ValueString()
		if mac == "" {
			return nil, nil
		}
		device, err := client.GetDeviceByMAC(ctx, site, mac)
		// An unknown MAC answers 400 api.err.UnknownDevice rather than 404, as
		// deviceWaitForState already allows for.
		var notFound *ui.NotFoundError
		if errors.As(err, &notFound) ||
			(err != nil && strings.Contains(err.Error(), "api.err.UnknownDevice")) {
			return nil, nil
		}
		return device, err
	}
}
