package unifi

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// lookupDataSource finds one object among those a resource would list, and
// reports a subset of what that resource would read from it. Each embedder
// names itself in its own Metadata, which cmd/metadata-contract-gen reads.
type lookupDataSource[M, S any] struct {
	dataSourceWithClient
	subject string
	schema  func(context.Context) schema.Schema
	// kit builds the resource whose list and read conversion are borrowed.
	kit func() (resource.ResourceWithConfigure, *resourcekit.Resource[M, S])
	// keys are the attributes besides id that select the object.
	keys []lookupKey[S]
	// keep, when set, drops listed objects that are of another kind.
	keep   func(*S) bool
	values func(context.Context, *M, *S) (map[string]attr.Value, diag.Diagnostics)
}

type lookupKey[S any] struct {
	name  string
	value func(*S) string
	// normalize, when set, is applied to both sides before comparing.
	normalize func(string) string
}

func (d *lookupDataSource[M, S]) Schema(
	ctx context.Context,
	_ datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	resp.Schema = d.schema(ctx)
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(ctx)
}

func (d *lookupDataSource[M, S]) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	var limit timeouts.Value
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("timeouts"), &limit)...)
	if resp.Diagnostics.HasError() {
		return
	}
	readTimeout, timeoutDiags := limit.Read(ctx, 20*time.Minute)
	resp.Diagnostics.Append(timeoutDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	configurable, kit := d.kit()
	var configured resource.ConfigureResponse
	configurable.Configure(ctx, resource.ConfigureRequest{ProviderData: d.client}, &configured)
	resp.Diagnostics.Append(configured.Diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}

	site, given := d.configString(ctx, req, "site", &resp.Diagnostics)
	if !given || site == "" {
		site = d.client.Site
	}

	keys := append([]lookupKey[S]{{name: "id", value: kit.Spec.Backend.GetID}}, d.keys...)
	var names, criteria []string
	var selected []func(*S) bool
	set := map[string]bool{}
	for _, key := range keys {
		names = append(names, "`"+key.name+"`")
		want, ok := d.configString(ctx, req, key.name, &resp.Diagnostics)
		if !ok {
			continue
		}
		set[key.name] = true
		criteria = append(criteria, fmt.Sprintf("%s %q", key.name, want))
		normalize := key.normalize
		if normalize == nil {
			normalize = func(s string) string { return s }
		}
		selected = append(selected, func(object *S) bool {
			return normalize(key.value(object)) == normalize(want)
		})
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if len(selected) == 0 {
		resp.Diagnostics.AddError("Missing Lookup Attribute",
			"Set one of "+strings.Join(names, ", ")+".")
		return
	}

	objects, err := kit.Spec.Backend.List(ctx, site)
	if err != nil {
		resp.Diagnostics.AddError("Error Reading "+d.subject,
			"Could not list the objects on site "+site+": "+resourcekit.DiagErrorText(err))
		return
	}
	var matches []*S
next:
	for i := range objects {
		if d.keep != nil && !d.keep(&objects[i]) {
			continue
		}
		for _, match := range selected {
			if !match(&objects[i]) {
				continue next
			}
		}
		matches = append(matches, &objects[i])
	}
	what := strings.Join(criteria, " and ")
	switch {
	case len(matches) == 0:
		resp.Diagnostics.AddError(d.subject+" Not Found",
			fmt.Sprintf("Nothing on site %q has %s.", site, what))
		return
	case len(matches) > 1:
		ids := make([]string, len(matches))
		for i, object := range matches {
			ids[i] = kit.Spec.Backend.GetID(object)
		}
		resp.Diagnostics.AddError("Ambiguous "+d.subject,
			fmt.Sprintf("Several objects on site %q have %s, with ids %s. Set id to choose one.",
				site, what, strings.Join(ids, ", ")))
		return
	}

	model, diags := kit.Project(ctx, site, matches[0])
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	values, diags := d.values(ctx, &model, matches[0])
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	values["id"] = types.StringValue(kit.Spec.Backend.GetID(matches[0]))
	values["site"] = types.StringValue(site)

	resp.State.Raw = req.Config.Raw.Copy()
	for name, value := range values {
		// A key the configuration set keeps the spelling written there.
		if set[name] {
			continue
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
}

// configString reads a string attribute, reporting whether it was set.
func (d *lookupDataSource[M, S]) configString(
	ctx context.Context,
	req datasource.ReadRequest,
	name string,
	diags *diag.Diagnostics,
) (string, bool) {
	var value attr.Value
	diags.Append(req.Config.GetAttribute(ctx, path.Root(name), &value)...)
	stringLike, ok := value.(basetypes.StringValuable)
	if !ok {
		return "", false
	}
	text, d2 := stringLike.ToStringValue(ctx)
	diags.Append(d2...)
	if text.IsNull() || text.IsUnknown() {
		return "", false
	}
	return text.ValueString(), true
}

// objectSubset keeps the members of a resource's nested object that the data
// source's own model declares, which leaves the object's secrets out.
func objectSubset(
	diags *diag.Diagnostics,
	object types.Object,
	keptTypes map[string]attr.Type,
) types.Object {
	keptValues := map[string]attr.Value{}
	for name := range keptTypes {
		keptValues[name] = object.Attributes()[name]
	}
	if object.IsNull() {
		return types.ObjectNull(keptTypes)
	}
	subset, d := types.ObjectValue(keptTypes, keptValues)
	diags.Append(d...)
	return subset
}
