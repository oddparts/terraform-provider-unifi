package resourcekit

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type kitProvider struct{ r *Resource[kitModel, kitSDK] }

func (p kitProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "unifi"
}
func (kitProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {}
func (kitProvider) Configure(context.Context, provider.ConfigureRequest, *provider.ConfigureResponse) {
}
func (kitProvider) DataSources(context.Context) []func() datasource.DataSource { return nil }
func (p kitProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return p.r }}
}

// TestFrameworkAcceptsARekeyedIdentityOnRefresh drives Read through the
// protocol server, where the framework's own identity check runs. Calling
// Read directly skips that check, so only this test proves the declared
// behaviour lets a re-keyed object through.
func TestFrameworkAcceptsARekeyedIdentityOnRefresh(t *testing.T) {
	ctx := context.Background()
	const oldID, newID = "0123456789abcdef01234567", "3f2b6c1e-8d4a-4b7e-9c2f-0a1b2c3d4e5f"
	r := kitResource(Backend[kitSDK]{
		Read: func(context.Context, string, string) (*kitSDK, error) {
			return &kitSDK{ID: newID, Name: new("probe")}, nil
		},
	})
	r.SchemaSpec.Resource = func(context.Context) schema.Schema {
		s := kitSchema(ctx)
		delete(s.Attributes, "timeouts")
		return s
	}
	r.SchemaSpec.Timeouts = timeouts.Opts{Create: true, Read: true, Update: true, Delete: true}
	server, err := providerserver.NewProtocol6WithError(kitProvider{r: r})()
	if err != nil {
		t.Fatal(err)
	}
	typeName := "unifi_kit_probe"
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	stateType := schemas.ResourceSchemas[typeName].ValueType()
	identities, err := server.GetResourceIdentitySchemas(ctx, &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatal(err)
	}
	identityType := identities.IdentitySchemas[typeName].ValueType()

	stateObject, ok := stateType.(tftypes.Object)
	if !ok {
		t.Fatalf("state type is %T, want an object", stateType)
	}
	timeoutsType := stateObject.AttributeTypes["timeouts"]
	state, err := tfprotov6.NewDynamicValue(stateType, tftypes.NewValue(stateType, map[string]tftypes.Value{
		"id":       tftypes.NewValue(tftypes.String, oldID),
		"site":     tftypes.NewValue(tftypes.String, "default"),
		"name":     tftypes.NewValue(tftypes.String, "probe"),
		"timeouts": tftypes.NewValue(timeoutsType, nil),
	}))
	if err != nil {
		t.Fatal(err)
	}
	identity, err := tfprotov6.NewDynamicValue(identityType, tftypes.NewValue(identityType, map[string]tftypes.Value{
		"id":   tftypes.NewValue(tftypes.String, oldID),
		"site": tftypes.NewValue(tftypes.String, "default"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName:        typeName,
		CurrentState:    &state,
		CurrentIdentity: &tfprotov6.ResourceIdentityData{IdentityData: &identity},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("refresh of a re-keyed object failed: %s: %s", d.Summary, d.Detail)
		}
	}
	got, err := resp.NewIdentity.IdentityData.Unmarshal(identityType)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	var id string
	if err := got.As(&fields); err != nil {
		t.Fatal(err)
	}
	if err := fields["id"].As(&id); err != nil {
		t.Fatal(err)
	}
	if id != newID {
		t.Errorf("identity id = %q, want %q", id, newID)
	}
}
