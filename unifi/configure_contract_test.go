package unifi

import (
	"context"
	"reflect"
	"sort"
	"testing"

	fwaction "github.com/hashicorp/terraform-plugin-framework/action"
	fwdatasource "github.com/hashicorp/terraform-plugin-framework/datasource"
	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"oddparts.dev/terraform-provider-unifi/internal/generated/metadatacontract"
)

// wantConfigurableSurfaces is the number of surfaces that accept provider
// data -- an exact count, not a floor. A surface that stops implementing
// Configure disappears from the enumeration below and every remaining row
// still passes, so this is what catches it. Raise it deliberately when a
// surface is added.
const wantConfigurableSurfaces = 66

// TestEveryConfigurableSurfaceAcceptsProviderData asserts, for every
// configurable surface, that Configure(nil) doesn't error, Configure(wrong
// type) does, and Configure(*Client) succeeds and changes the receiver
// (storesProviderData explains why "changed the receiver" rather than a
// named field).
func TestEveryConfigurableSurfaceAcceptsProviderData(t *testing.T) {
	surfaces := configurableSurfaces(t)

	if len(surfaces) != wantConfigurableSurfaces {
		t.Fatalf("%d configurable surface(s), want exactly %d.\n"+
			"    A surface that stops accepting provider data leaves every other row\n"+
			"    passing, so this count is the only thing that reports it.",
			len(surfaces), wantConfigurableSurfaces)
	}

	// A count alone doesn't survive a substitution: one surface dropping out
	// while another drops in leaves the total at 42 and every row passing, so
	// the set is checked too. The expected set is derived from the metadata
	// contract's receivers (minus the provider, which isn't configurable)
	// rather than frozen again here, so there's one list of surfaces in the
	// tree rather than two that can disagree.
	expected := map[string]bool{}
	for receiver, served := range metadatacontract.FrozenTypeNames {
		if served == "unifi" {
			continue
		}
		expected[receiver] = true
	}
	var arrived, departed []string
	for name := range surfaces {
		if !expected[name] {
			arrived = append(arrived, name)
		}
	}
	for name := range expected {
		if _, still := surfaces[name]; !still {
			departed = append(departed, name)
		}
	}
	sort.Strings(arrived)
	sort.Strings(departed)
	if len(arrived) > 0 || len(departed) > 0 {
		t.Errorf("the configurable set no longer matches the frozen surface contract.\n"+
			"    arrived, configurable but not in the contract: %v\n"+
			"    departed, in the contract but no longer configurable: %v\n\n"+
			"    Equal numbers of each leave the count at %d and every row passing,\n"+
			"    which is why the set is compared and not just its size.",
			arrived, departed, wantConfigurableSurfaces)
	}

	names := make([]string, 0, len(surfaces))
	for name := range surfaces {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		configure := surfaces[name]
		t.Run(name, func(t *testing.T) {
			t.Run("nil provider data does not error", func(t *testing.T) {
				if errored, _ := configure(nil); errored {
					t.Error("Configure() errored on nil provider data, which the framework " +
						"sends before the provider has configured itself")
				}
			})
			t.Run("wrong type produces error", func(t *testing.T) {
				if errored, _ := configure("wrong"); !errored {
					t.Error("Configure() accepted provider data of the wrong type without " +
						"a diagnostic, so a misconfigured provider would fail later and elsewhere")
				}
			})
			t.Run("correct type does not error", func(t *testing.T) {
				if errored, _ := configure(&Client{}); errored {
					t.Error("Configure() errored on a correct *Client")
				}
			})
			t.Run("correct type is stored", func(t *testing.T) {
				_, configured := configure(&Client{})
				if !storesProviderData(configured) {
					t.Error("Configure() accepted a *Client and left the receiver unchanged, " +
						"so the surface has no client to work with")
				}
			})
		})
	}

	t.Logf("%d configurable surface(s) x 4 assertions", len(surfaces))
}

// TestEveryListResourceAcceptsProviderData asserts Configure behavior for
// every registered list resource.
func TestEveryListResourceAcceptsProviderData(t *testing.T) {
	ctx := context.Background()
	for _, newLR := range (&unifiProvider{}).ListResources(ctx) {
		lr, ok := newLR().(fwlist.ListResourceWithConfigure)
		if !ok {
			t.Errorf("%T does not implement list.ListResourceWithConfigure", newLR())
			continue
		}
		var nilResp fwresource.ConfigureResponse
		lr.Configure(ctx, fwresource.ConfigureRequest{ProviderData: nil}, &nilResp)
		if nilResp.Diagnostics.HasError() {
			t.Errorf("%s: Configure(nil) errored: %v", goTypeName(lr), nilResp.Diagnostics)
		}
		var badResp fwresource.ConfigureResponse
		lr.Configure(ctx, fwresource.ConfigureRequest{ProviderData: "wrong"}, &badResp)
		if !badResp.Diagnostics.HasError() {
			t.Errorf("%s: Configure(wrong type) did not error", goTypeName(lr))
		}
		var okResp fwresource.ConfigureResponse
		lr.Configure(ctx, fwresource.ConfigureRequest{ProviderData: &Client{}}, &okResp)
		if okResp.Diagnostics.HasError() {
			t.Errorf("%s: Configure(&Client{}) errored: %v", goTypeName(lr), okResp.Diagnostics)
		}
	}
}

// TestEveryIdentifiedResourceHasValidIdentitySchema verifies every resource
// with identity declares id (and site when site-scoped).
func TestEveryIdentifiedResourceHasValidIdentitySchema(t *testing.T) {
	ctx := context.Background()
	for _, newR := range (&unifiProvider{}).Resources(ctx) {
		r := newR()
		var meta fwresource.MetadataResponse
		r.Metadata(ctx, fwresource.MetadataRequest{ProviderTypeName: "unifi"}, &meta)

		var schemaResp fwresource.SchemaResponse
		r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
		if schemaResp.Diagnostics.HasError() {
			t.Errorf("%s: Schema() errored: %v", meta.TypeName, schemaResp.Diagnostics)
			continue
		}
		_, hasSite := schemaResp.Schema.Attributes["site"]

		withID, ok := r.(fwresource.ResourceWithIdentity)
		if !ok {
			continue
		}
		var idResp fwresource.IdentitySchemaResponse
		withID.IdentitySchema(ctx, fwresource.IdentitySchemaRequest{}, &idResp)
		if idResp.Diagnostics.HasError() {
			t.Errorf("%s: IdentitySchema() errored: %v", meta.TypeName, idResp.Diagnostics)
			continue
		}
		if _, ok := idResp.IdentitySchema.Attributes["id"]; !ok {
			t.Errorf("%s: IdentitySchema missing 'id'", meta.TypeName)
		}
		_, idHasSite := idResp.IdentitySchema.Attributes["site"]
		if hasSite && !idHasSite {
			t.Errorf("%s: site-scoped resource IdentitySchema missing 'site'", meta.TypeName)
		}
		if !hasSite && idHasSite {
			t.Errorf("%s: unscoped resource IdentitySchema unexpectedly has 'site'", meta.TypeName)
		}
	}
}

// configurableSurfaces maps each surface's Go type name to a function that runs
// its Configure with the given provider data and reports whether it errored.
func configurableSurfaces(t *testing.T) map[string]func(any) (bool, any) {
	t.Helper()
	ctx := context.Background()
	provider := &unifiProvider{}
	out := map[string]func(any) (bool, any){}

	for _, newResource := range provider.Resources(ctx) {
		if s, ok := newResource().(fwresource.ResourceWithConfigure); ok {
			out[goTypeName(s)] = func(data any) (bool, any) {
				fresh, ok := freshCopy(s)
				if !ok {
					t.Errorf("%s: freshCopy produced a %T, not a fwresource.ResourceWithConfigure", goTypeName(s), fresh)
					return true, nil
				}
				resp := &fwresource.ConfigureResponse{}
				fresh.Configure(ctx, fwresource.ConfigureRequest{ProviderData: data}, resp)
				return resp.Diagnostics.HasError(), fresh
			}
		}
	}
	for _, newDataSource := range provider.DataSources(ctx) {
		if s, ok := newDataSource().(fwdatasource.DataSourceWithConfigure); ok {
			out[goTypeName(s)] = func(data any) (bool, any) {
				fresh, ok := freshCopy(s)
				if !ok {
					t.Errorf("%s: freshCopy produced a %T, not a fwdatasource.DataSourceWithConfigure", goTypeName(s), fresh)
					return true, nil
				}
				resp := &fwdatasource.ConfigureResponse{}
				fresh.Configure(ctx, fwdatasource.ConfigureRequest{ProviderData: data}, resp)
				return resp.Diagnostics.HasError(), fresh
			}
		}
	}
	for _, newAction := range provider.Actions(ctx) {
		if s, ok := newAction().(fwaction.ActionWithConfigure); ok {
			out[goTypeName(s)] = func(data any) (bool, any) {
				fresh, ok := freshCopy(s)
				if !ok {
					t.Errorf("%s: freshCopy produced a %T, not a fwaction.ActionWithConfigure", goTypeName(s), fresh)
					return true, nil
				}
				resp := &fwaction.ConfigureResponse{}
				fresh.Configure(ctx, fwaction.ConfigureRequest{ProviderData: data}, resp)
				return resp.Diagnostics.HasError(), fresh
			}
		}
	}
	return out
}

// storesProviderData reports whether Configure left any mark on the receiver.
//
// It compares a freshly configured surface against an untouched one of the same
// type rather than reading a named field, because the surfaces do not agree on
// what to call what they store.
func storesProviderData(configured any) bool {
	if configured == nil {
		return false
	}
	fresh, _ := freshCopy(configured)
	return !reflect.DeepEqual(fresh, configured)
}

// freshCopy returns a zero value of surface's concrete type, typed as T so
// no caller needs an assertion of its own. The assertion lives here, once:
// it cannot fail in practice, since the caller already established surface
// satisfies T, but reporting ok rather than panicking keeps that reasoning
// falsifiable instead of assumed.
func freshCopy[T any](surface T) (T, bool) {
	v := reflect.ValueOf(surface)
	var made any
	if v.Kind() == reflect.Ptr {
		made = reflect.New(v.Type().Elem()).Interface()
	} else {
		made = reflect.Zero(v.Type()).Interface()
	}
	fresh, ok := made.(T)
	return fresh, ok
}

// goTypeName is a surface's type without its pointer or package.
func goTypeName(surface any) string {
	return reflect.TypeOf(surface).Elem().Name()
}
