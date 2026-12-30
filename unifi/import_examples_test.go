package unifi

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// Runs each documented import command through the resource's ImportState.
// A name the resource cannot look up lands in `id`, which is what this catches.
func TestImportExamplesAreAccepted(t *testing.T) {
	ctx := context.Background()
	command := regexp.MustCompile(`(?m)^terraform import \S+ (?:"([^"]+)"|(\S+))$`)

	for _, newResource := range New().Resources(ctx) {
		r := newResource()
		importer, ok := r.(resource.ResourceWithImportState)
		if !ok {
			continue
		}
		// Configure wires the name lookups; nothing here reaches a controller.
		if configurable, ok := r.(resource.ResourceWithConfigure); ok {
			client := &Client{ApiClient: &ui.ApiClient{}, Site: "default"}
			configurable.Configure(ctx, resource.ConfigureRequest{ProviderData: client}, &resource.ConfigureResponse{})
		}
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "unifi"}, &meta)
		name := meta.TypeName

		script, err := os.ReadFile("../examples/resources/" + name + "/import.sh")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, match := range command.FindAllStringSubmatch(string(script), -1) {
			handle := match[1] + match[2]
			t.Run(name+" "+handle, func(t *testing.T) {
				// A MAC is resolved against the controller, so only its shape is checked.
				_, afterSite, _ := strings.Cut(handle, ":")
				switch {
				case name == "unifi_device" && (deviceMACPattern.MatchString(handle) || deviceMACPattern.MatchString(afterSite)),
					name == "unifi_client" && clientMACPattern.MatchString(handle),
					name == "unifi_power_supervisor" && (powerSupervisorMACPattern.MatchString(handle) || powerSupervisorMACPattern.MatchString(afterSite)):
					return
				}

				var schema resource.SchemaResponse
				r.Schema(ctx, resource.SchemaRequest{}, &schema)
				state := tfsdk.State{
					Schema: schema.Schema,
					Raw:    tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil),
				}
				resp := &resource.ImportStateResponse{State: state}
				// The WAN's own ImportState writes private state, which only the framework can build.
				if wan, ok := r.(*wanKitResource); ok {
					importer = &wan.Resource
				}
				// The BGP one asks the controller which id the site has.
				if bgp, ok := r.(*bgpKitResource); ok {
					importer = &bgp.Resource
				}
				importer.ImportState(ctx, resource.ImportStateRequest{ID: handle}, resp)
				if resp.Diagnostics.HasError() {
					t.Fatal(resp.Diagnostics)
				}

				var id, site types.String
				resp.State.GetAttribute(ctx, path.Root("id"), &id)
				resp.State.GetAttribute(ctx, path.Root("site"), &site)
				switch value := id.ValueString(); {
				case id.IsNull(): // imported by name
				case controllerIDExample.MatchString(value):
				case name == "unifi_firewall_policy_order" && zonePairExample.MatchString(value):
				case value == "default": // a site singleton, identified by its site
				default:
					t.Errorf("id = %q (site %q): not an ID the controller assigns", value, site.ValueString())
				}
			})
		}
	}
}

var (
	controllerIDExample = regexp.MustCompile(`^[0-9a-f]{24}$`)
	zonePairExample     = regexp.MustCompile(`^[0-9a-f]{24}:[0-9a-f]{24}$`)
)
