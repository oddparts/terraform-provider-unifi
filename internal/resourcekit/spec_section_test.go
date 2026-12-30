package resourcekit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// ssModel stands in for settingResourceModel: one section attribute (plus a
// second field a real whole-resource model would have but a section Spec
// never touches).
type ssModel struct {
	Other   types.String `tfsdk:"other"`
	Section types.Object `tfsdk:"section"`
}

// ssSDK stands in for a settings.T struct: two independent wire fields, so a
// patch of one is distinguishable from a patch of both.
type ssSDK struct {
	Name  *string
	Extra *string
}

type ssPatch struct {
	Name  ui.Opt[string] `json:"name,omitzero"`
	Extra ui.Opt[string] `json:"extra,omitzero"`
}

type ssSectionModel struct {
	Name  types.String `tfsdk:"name"`
	Extra types.String `tfsdk:"extra"`
}

func echo[S any](in *S) (*S, error) { return in, nil }

// documentWrites answers a patch with what write makes of the members sent.
func documentWrites[M, S, P any](write func(*S) (*S, error)) Patcher[M, S] {
	from := CreateFrom[M, S, P](func(_ context.Context, _ string, in *S) (*S, error) { return write(in) })
	return PatchBackend[M, S, P]{Patch: func(ctx context.Context, site, _ string, p *P) (*S, error) {
		return from(ctx, site, Change[M]{}, p)
	}}
}

func ssAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{"name": types.StringType, "extra": types.StringType}
}

func ssSpec(backend Backend[ssSDK], write func(*ssSDK) (*ssSDK, error)) Spec[ssSectionModel, ssSDK] {
	return Spec[ssSectionModel, ssSDK]{
		TypeName: "ss_probe",
		Subject:  "SS Probe",
		New:      func() *ssSDK { return &ssSDK{} },
		Fields: []Field[ssSectionModel, ssSDK]{
			Patched(StringField[ssSectionModel, ssSDK]{
				Wire:  "name",
				Model: func(m *ssSectionModel) *types.String { return &m.Name },
				SDK:   func(s *ssSDK) **string { return &s.Name },
				Elide: KeepZero,
			}, func(p *ssPatch) *ui.Opt[string] { return &p.Name }),
			Patched(StringField[ssSectionModel, ssSDK]{
				Wire:  "extra",
				Model: func(m *ssSectionModel) *types.String { return &m.Extra },
				SDK:   func(s *ssSDK) **string { return &s.Extra },
				Elide: KeepZero,
			}, func(p *ssPatch) *ui.Opt[string] { return &p.Extra }),
		},
		Backend: backend,
		Patch:   documentWrites[ssSectionModel, ssSDK, ssPatch](write),
	}
}

// ssSectionObject builds a section object with Name set (or left null) and
// Extra always null -- every test case here configures at most Name, using
// Extra purely to observe how a plan-conditioned field is treated.
func ssSectionObject(t *testing.T, name *string) types.Object {
	t.Helper()
	ctx := context.Background()
	nameValue := types.StringNull()
	if name != nil {
		nameValue = types.StringValue(*name)
	}
	object, diags := types.ObjectValueFrom(ctx, ssAttrTypes(), ssSectionModel{
		Name: nameValue, Extra: types.StringNull(),
	})
	if diags.HasError() {
		t.Fatalf("build section object: %v", diags)
	}
	return object
}

// ssExtraSDK stands in for a second controller document -- usg_geo,
// ips_suppression -- mapping onto the SAME section model as ssSDK, on its
// own wire member.
type ssExtraSDK struct {
	Value *string
}

type ssExtraPatch struct {
	Value ui.Opt[string] `json:"value,omitzero"`
}

func ssExtraSpec(backend Backend[ssExtraSDK], write func(*ssExtraSDK) (*ssExtraSDK, error)) Spec[ssSectionModel, ssExtraSDK] {
	return Spec[ssSectionModel, ssExtraSDK]{
		TypeName: "ss_probe_extra",
		Subject:  "SS Probe Extra",
		New:      func() *ssExtraSDK { return &ssExtraSDK{} },
		Fields: []Field[ssSectionModel, ssExtraSDK]{
			Patched(StringField[ssSectionModel, ssExtraSDK]{
				Wire:  "value",
				Model: func(m *ssSectionModel) *types.String { return &m.Extra },
				SDK:   func(s *ssExtraSDK) **string { return &s.Value },
				Elide: KeepZero,
			}, func(p *ssExtraPatch) *ui.Opt[string] { return &p.Value }),
		},
		Backend: backend,
		Patch:   documentWrites[ssSectionModel, ssExtraSDK, ssExtraPatch](write),
	}
}

// fakeDocument is a Document[ssSectionModel] that only logs that it ran --
// for TestSpecSectionWritesExtraDocumentsAfterThePrimaryInOrder and
// TestSpecSectionExtraErrorAbortsBeforeLaterExtras, which care about call
// order rather than what goes on the wire (ssExtraSDK covers
// that instead).
type fakeDocument struct {
	name     string
	calls    *[]string
	writeErr error
}

func (f fakeDocument) Write(context.Context, string, *ssSectionModel, *ssSectionModel, *ssSectionModel, string) diag.Diagnostics {
	*f.calls = append(*f.calls, "write:"+f.name)
	var diags diag.Diagnostics
	if f.writeErr != nil {
		diags.AddError("Error Writing "+f.name, f.writeErr.Error())
	}
	return diags
}

func (f fakeDocument) Read(context.Context, string, *ssSectionModel) diag.Diagnostics {
	*f.calls = append(*f.calls, "read:"+f.name)
	return nil
}

func TestSpecSectionWritesOnlyThePlanSetFields(t *testing.T) {
	var sent *ssSDK
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{}, func(in *ssSDK) (*ssSDK, error) {
			sent = in
			return in, nil
		}),
	}

	name := "foo"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	diags := section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if sent == nil || sent.Name == nil || *sent.Name != "foo" || sent.Extra != nil {
		t.Errorf("sent %+v, want name alone (extra was never set in the plan)", sent)
	}
}

func TestSpecSectionWriteSkipsAnEmptyPatch(t *testing.T) {
	called := false
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{}, func(in *ssSDK) (*ssSDK, error) {
			called = true
			return in, nil
		}),
	}

	// Configured (the object itself is non-null) but every member is null:
	// nothing for the plan to have set.
	plan := ssModel{Section: ssSectionObject(t, nil)}
	diags := section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if diags.HasError() {
		t.Fatalf("a configured-but-empty section object must not error: %v", diags)
	}
	if called {
		t.Error("an empty patch was sent; it should have been skipped")
	}
}

// TestSpecSectionWriteDiagnosticNeverCarriesTheRealSDKsPayload is the
// load-bearing regression test for the guest_access-secrets-review finding:
// go-unifi's client appends the raw request body to every non-2xx error
// ("... \npayload: {...}"), redacted by a fixed substring list keyed on
// field NAME that the SDK guesses at without ever consulting this
// provider's own schema. Eleven of guest_access's 18 Sensitive wire names
// (and snmp's community) are outside that list, so a failed write printed
// them verbatim into a practitioner-visible diagnostic -- the console, CI
// logs, TF_LOG files, Terraform Cloud run logs.
//
// This drives the real pinned go-unifi client (ui.New, the same
// constructor every kit backend uses) against an httptest server that
// returns a genuine 400, so the error text this test inspects is whatever
// unifi.go's doRequest actually formats today, not a string this test
// wrote. A future go-unifi bump that changes the marker text, the field
// order, or drops the payload tail entirely changes what this test
// exercises along with it, instead of leaving a hand-built stand-in green
// while the real thing silently stops matching.
func TestSpecSectionWriteDiagnosticNeverCarriesTheRealSDKsPayload(t *testing.T) {
	const marker = "LEAKMARK-should-never-reach-a-diagnostic"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/proxy/network/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
			return
		}
		// Every other request -- including the real PUT
		// PatchSetting sends -- is rejected, so the client's real
		// error-formatting path runs and appends its own payload tail.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"meta":{"rc":"error","msg":"api.err.InvalidPayload"}}`))
	}))
	t.Cleanup(server.Close)

	client, err := ui.New(context.Background(), &ui.Config{
		BaseURL: server.URL, APIKey: "test-key",
		// v1.113.0 stopped attaching request bodies to errors by default.
		// Opt in: this test exists to prove the provider's own strip works
		// when a body IS attached, and the premise check below fails loudly
		// if this flag ever stops producing one.
		IncludeRequestBodyInErrors: true,
	})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	// This test only proves DiagErrorText does anything if the SDK actually
	// appends a request body for it to strip. jamesbraid/go-unifi v1.113.0
	// made that opt-in, so on a later pin the assertions below would pass on
	// an error that never carried the secret in the first place. Check the
	// premise rather than letting the test go quietly hollow.
	probe := &settings.GuestAccessPatch{StripeApiKey: ui.Set(marker)}
	rawErr := client.PatchSetting(context.Background(), "default", probe, &settings.GuestAccess{})
	if rawErr == nil {
		t.Fatal("the probe write succeeded, so the SDK never formatted an error")
	}
	if !strings.Contains(rawErr.Error(), "\npayload: ") {
		t.Fatalf("the SDK no longer puts the request body in its errors, so this test "+
			"no longer exercises DiagErrorText. Set Config.IncludeRequestBodyInErrors "+
			"to restore it, or retire the test. Raw error: %q", rawErr.Error())
	}
	// The value itself may already be scrubbed here: since v1.112.0 the SDK
	// redacts wire names the controller declares sensitive. The strip below
	// exists for the names the controller does NOT declare, so the premise
	// is a payload tail being attached at all, not the secret surviving it.

	// x_stripe_api_key is a real settings.GuestAccess field, and one of the
	// five genuine credentials the review measured leaking through this
	// exact path -- wire name unmatched by the SDK's own redaction
	// substrings, same as it was in production.
	attrTypes := map[string]attr.Type{"stripe_api_key": types.StringType}
	spec := Spec[sdkPayloadProbeModel, settings.GuestAccess]{
		TypeName: "sdk_payload_probe",
		Subject:  "SDK Payload Probe",
		New:      func() *settings.GuestAccess { return &settings.GuestAccess{} },
		Fields: []Field[sdkPayloadProbeModel, settings.GuestAccess]{
			Patched(StringField[sdkPayloadProbeModel, settings.GuestAccess]{
				Wire:  "x_stripe_api_key",
				Model: func(m *sdkPayloadProbeModel) *types.String { return &m.StripeApiKey },
				SDK:   func(s *settings.GuestAccess) **string { return &s.StripeApiKey },
				Elide: KeepZero,
			}, func(p *settings.GuestAccessPatch) *ui.Opt[string] { return &p.StripeApiKey }),
		},
		Patch: PatchBackend[sdkPayloadProbeModel, settings.GuestAccess, settings.GuestAccessPatch]{
			Patch: func(ctx context.Context, site, _ string, p *settings.GuestAccessPatch) (*settings.GuestAccess, error) {
				stored := new(settings.GuestAccess)
				return stored, client.PatchSetting(ctx, site, p, stored)
			},
		},
	}

	section := SpecSection[ssModel, sdkPayloadProbeModel, settings.GuestAccess]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   attrTypes,
		Spec:        spec,
	}

	object, diags := types.ObjectValueFrom(context.Background(), attrTypes, sdkPayloadProbeModel{
		StripeApiKey: types.StringValue(marker),
	})
	if diags.HasError() {
		t.Fatalf("build section object: %v", diags)
	}
	plan := ssModel{Section: object}

	writeDiags := section.Write(context.Background(), "default", &plan, nil, "Creating")
	if !writeDiags.HasError() {
		t.Fatal("expected the controller's 400 to produce a diagnostic")
	}
	for _, d := range writeDiags.Errors() {
		if strings.Contains(d.Detail(), marker) {
			t.Errorf("diagnostic detail carries the real SDK's request payload verbatim: %q", d.Detail())
		}
		if strings.Contains(d.Detail(), "payload:") {
			t.Errorf("diagnostic detail still carries a payload tail: %q", d.Detail())
		}
	}
}

// sdkPayloadProbeModel is the minimal model
// TestSpecSectionWriteDiagnosticNeverCarriesTheRealSDKsPayload needs: one
// string attribute standing in for a Sensitive field on a real SDK struct.
type sdkPayloadProbeModel struct {
	StripeApiKey types.String `tfsdk:"stripe_api_key"`
}

// TestSpecSectionWriteDiagnosticDropsAHandBuiltSDKShapedPayload documents
// the shape unifi.go's doRequest formats a non-2xx error in
// ("... \npayload: {...}"), against a string this test constructs rather
// than the SDK's own. Kept alongside
// TestSpecSectionWriteDiagnosticNeverCarriesTheRealSDKsPayload (the
// load-bearing case, which drives the real client) because a hand-built
// string is cheap to read and exercises the truncation directly, but it
// cannot by itself prove the fix still matches a future SDK format change
// -- only the real-client test can.
func TestSpecSectionWriteDiagnosticDropsAHandBuiltSDKShapedPayload(t *testing.T) {
	sdkErr := errors.New(
		"api.err.InvalidPayload (400 Bad Request) for PUT https://example.invalid/api/s/default/set/setting/guest_access\n" +
			`payload: {"key":"guest_access","name":"LEAKMARK-should-never-reach-a-diagnostic"}`,
	)
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{}, func(in *ssSDK) (*ssSDK, error) {
			return nil, sdkErr
		}),
	}

	name := "foo"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	diags := section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if !diags.HasError() {
		t.Fatal("expected the backend's error to produce a diagnostic")
	}
	for _, d := range diags.Errors() {
		if strings.Contains(d.Detail(), "LEAKMARK") {
			t.Errorf("diagnostic detail carries the SDK's request payload verbatim: %q", d.Detail())
		}
		if strings.Contains(d.Detail(), "payload:") {
			t.Errorf("diagnostic detail still carries a payload tail: %q", d.Detail())
		}
	}
}

func TestSpecSectionWriteAfterReceiveSeesThePlanAsPrior(t *testing.T) {
	var sawPriorName, sawPriorExtra string
	var sawPriorExtraNull bool
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{}, func(in *ssSDK) (*ssSDK, error) {
			return &ssSDK{Name: new("server-normalized"), Extra: new("server-extra")}, nil
		}),
		AfterReceive: func(_ context.Context, _ *ssSDK, model *ssSectionModel, prior ssSectionModel) diag.Diagnostics {
			sawPriorName = prior.Name.ValueString()
			sawPriorExtraNull = prior.Extra.IsNull()
			sawPriorExtra = prior.Extra.ValueString()
			// mgmt-style plan-conditioned null: extra wasn't in the plan, so
			// null it regardless of what the controller reported.
			if prior.Extra.IsNull() {
				model.Extra = types.StringNull()
			}
			return nil
		},
	}

	name := "plan-value"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	diags := section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if sawPriorName != "plan-value" {
		t.Errorf("AfterReceive saw prior.Name = %q, want %q", sawPriorName, "plan-value")
	}
	if !sawPriorExtraNull {
		t.Errorf("AfterReceive saw prior.Extra = %q, want null (unset in the plan)", sawPriorExtra)
	}

	var got ssSectionModel
	diags = plan.Section.As(context.Background(), &got, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		t.Fatalf("decode written-back section: %v", diags)
	}
	if got.Name.ValueString() != "server-normalized" {
		t.Errorf("name = %q, want what the controller stored", got.Name.ValueString())
	}
	if !got.Extra.IsNull() {
		t.Errorf("extra = %v, want null (AfterReceive's plan-conditioned null)", got.Extra)
	}
}

func TestSpecSectionReadUnconfiguredIsNullAndNeverFetches(t *testing.T) {
	called := false
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{
			Read: func(context.Context, string, string) (*ssSDK, error) {
				called = true
				return &ssSDK{}, nil
			},
		}, nil),
	}

	plan := ssModel{Section: types.ObjectNull(ssAttrTypes())}
	var out ssModel
	diags := section.Read(context.Background(), "site-1", &plan, &out)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if called {
		t.Error("Backend.Read was called for an unconfigured section")
	}
	if !out.Section.IsNull() {
		t.Errorf("section = %v, want null", out.Section)
	}
}

func TestSpecSectionReadFetchesAndAfterReceiveSeesThePlanAsPrior(t *testing.T) {
	var sawPriorName string
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{
			Read: func(context.Context, string, string) (*ssSDK, error) {
				return &ssSDK{Name: new("server-name"), Extra: new("server-extra")}, nil
			},
		}, nil),
		AfterReceive: func(_ context.Context, _ *ssSDK, model *ssSectionModel, prior ssSectionModel) diag.Diagnostics {
			sawPriorName = prior.Name.ValueString()
			if prior.Extra.IsNull() {
				model.Extra = types.StringNull()
			}
			return nil
		},
	}

	name := "configured-name"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	var out ssModel
	diags := section.Read(context.Background(), "site-1", &plan, &out)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if sawPriorName != "configured-name" {
		t.Errorf("AfterReceive saw prior.Name = %q, want the plan's own value %q",
			sawPriorName, "configured-name")
	}

	var got ssSectionModel
	diags = out.Section.As(context.Background(), &got, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		t.Fatalf("decode read section: %v", diags)
	}
	if got.Name.ValueString() != "server-name" {
		t.Errorf("name = %q, want the fetched value %q", got.Name.ValueString(), "server-name")
	}
	if !got.Extra.IsNull() {
		t.Errorf("extra = %v, want null (AfterReceive's plan-conditioned null)", got.Extra)
	}
}

func TestSpecSectionWritesExtraDocumentsAfterThePrimaryInOrder(t *testing.T) {
	var calls []string
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{}, func(in *ssSDK) (*ssSDK, error) {
			calls = append(calls, "primary")
			return in, nil
		}),
		Extra: []Document[ssSectionModel]{
			fakeDocument{name: "first", calls: &calls},
			fakeDocument{name: "second", calls: &calls},
		},
	}

	name := "foo"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	diags := section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	want := []string{"primary", "write:first", "write:second"}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("call order = %v, want %v", calls, want)
	}
}

// TestSpecSectionSkipsAnExtraWithNothingToWrite exercises a real SpecDocument
// Extra (not the logging fakeDocument), since the behaviour under test is
// whether it has anything to send: a plan that never named the Extra's field
// must not send it, yet the Extra must still be read.
func TestSpecSectionSkipsAnExtraWithNothingToWrite(t *testing.T) {
	var writeCalled, readCalled bool
	extra := SpecDocument[ssSectionModel, ssExtraSDK]{
		Spec: ssExtraSpec(Backend[ssExtraSDK]{
			Read: func(context.Context, string, string) (*ssExtraSDK, error) {
				readCalled = true
				return &ssExtraSDK{Value: new("hydrated")}, nil
			},
		}, func(in *ssExtraSDK) (*ssExtraSDK, error) {
			writeCalled = true
			return in, nil
		}),
	}
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{
			Read: func(context.Context, string, string) (*ssSDK, error) {
				return &ssSDK{Name: new("server-name")}, nil
			},
		}, echo),
		Extra: []Document[ssSectionModel]{extra},
	}

	// The plan sets name (the primary's own field) but leaves extra null:
	// the Extra has nothing to send even though the section itself is
	// configured.
	name := "foo"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	diags := section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if writeCalled {
		t.Error("the Extra sent an empty patch; it should have been skipped")
	}

	var out ssModel
	diags = section.Read(context.Background(), "site-1", &plan, &out)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if !readCalled {
		t.Error("the Extra's Read was not called; an Extra must be read even when its write was skipped")
	}
	var got ssSectionModel
	diags = out.Section.As(context.Background(), &got, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		t.Fatalf("decode read section: %v", diags)
	}
	if got.Extra.ValueString() != "hydrated" {
		t.Errorf("extra = %q, want the fetched value %q (hydrated even though never configured)",
			got.Extra.ValueString(), "hydrated")
	}
}

func TestSpecSectionExtraErrorAbortsBeforeLaterExtras(t *testing.T) {
	var calls []string
	failing := fakeDocument{name: "failing", calls: &calls, writeErr: errors.New("boom")}
	never := fakeDocument{name: "never", calls: &calls}
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{}, func(in *ssSDK) (*ssSDK, error) {
			calls = append(calls, "primary")
			return in, nil
		}),
		Extra: []Document[ssSectionModel]{failing, never},
	}

	name := "foo"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	diags := section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if !diags.HasError() {
		t.Fatal("expected an error from the failing Extra")
	}
	want := []string{"primary", "write:failing"}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %v, want %v (the second Extra must never run)", calls, want)
	}
}

// TestSpecDocumentOnReadNotFoundIsReportedAsItsDiagnostics pins
// OnReadNotFound's two branches: set gets its own diagnostics, nil leaves
// the model untouched with no diagnostic at all -- a read-time not-found is
// ordinarily benign (the document may simply not exist yet).
func TestSpecDocumentOnReadNotFoundIsReportedAsItsDiagnostics(t *testing.T) {
	notFound := &ui.NotFoundError{Type: "SSProbeExtra", Attr: "id", Value: "site-1"}
	tooOld := func(err error) diag.Diagnostics {
		var diags diag.Diagnostics
		diags.AddError("SS Probe Extra is too old for this controller", err.Error())
		return diags
	}

	t.Run("set", func(t *testing.T) {
		document := SpecDocument[ssSectionModel, ssExtraSDK]{
			Spec: ssExtraSpec(Backend[ssExtraSDK]{
				Read: func(context.Context, string, string) (*ssExtraSDK, error) {
					return nil, notFound
				},
			}, nil),
			OnReadNotFound: tooOld,
		}
		var model ssSectionModel
		diags := document.Read(context.Background(), "site-1", &model)
		if !diags.HasError() {
			t.Fatal("expected OnReadNotFound's diagnostics")
		}
		got := diags.Errors()
		if len(got) != 1 || got[0].Summary() != "SS Probe Extra is too old for this controller" {
			t.Errorf("diagnostics = %v, want OnReadNotFound's own diagnostic", diags)
		}
		if !strings.Contains(got[0].Detail(), notFound.Error()) {
			t.Errorf("detail = %q, want it to carry the backend's own not-found error %q",
				got[0].Detail(), notFound.Error())
		}
	})

	t.Run("nil", func(t *testing.T) {
		document := SpecDocument[ssSectionModel, ssExtraSDK]{
			Spec: ssExtraSpec(Backend[ssExtraSDK]{
				Read: func(context.Context, string, string) (*ssExtraSDK, error) {
					return nil, notFound
				},
			}, nil),
		}
		model := ssSectionModel{Name: types.StringValue("untouched"), Extra: types.StringValue("also-untouched")}
		diags := document.Read(context.Background(), "site-1", &model)
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}
		if model.Name.ValueString() != "untouched" || model.Extra.ValueString() != "also-untouched" {
			t.Errorf("model = %+v, want untouched (nil OnReadNotFound leaves the model alone)", model)
		}
	})
}

// TestSpecDocumentOnWriteNotFoundIsReportedAsItsDiagnostics pins
// OnWriteNotFound's two branches: set gets its own diagnostics; nil falls
// back to today's plain "Error <verb> <Subject>" diagnostic -- a
// write-time not-found is still a failure to write what the plan asked
// for, unlike a read-time one, unless a document opts into something else.
func TestSpecDocumentOnWriteNotFoundIsReportedAsItsDiagnostics(t *testing.T) {
	notFound := &ui.NotFoundError{Type: "SSProbeExtra", Attr: "id", Value: "site-1"}
	tooOld := func(err error) diag.Diagnostics {
		var diags diag.Diagnostics
		diags.AddError("SS Probe Extra is too old for this controller", err.Error())
		return diags
	}

	// usg_geo's own write reports a not-found as "Geo
	// IP Filtering Not Supported By This Controller" (writeUsgGeo).
	t.Run("set", func(t *testing.T) {
		document := SpecDocument[ssSectionModel, ssExtraSDK]{
			Spec: ssExtraSpec(Backend[ssExtraSDK]{}, func(in *ssExtraSDK) (*ssExtraSDK, error) {
				return nil, notFound
			}),
			OnWriteNotFound: tooOld,
		}
		plan := ssSectionModel{Extra: types.StringValue("configured")}
		prior := plan
		diags := document.Write(context.Background(), "site-1", &plan, &ssSectionModel{}, &prior, "Creating")
		if !diags.HasError() {
			t.Fatal("expected OnWriteNotFound's diagnostics")
		}
		got := diags.Errors()
		if len(got) != 1 || got[0].Summary() != "SS Probe Extra is too old for this controller" {
			t.Errorf("diagnostics = %v, want OnWriteNotFound's own diagnostic", diags)
		}
	})

	t.Run("nil", func(t *testing.T) {
		document := SpecDocument[ssSectionModel, ssExtraSDK]{
			Spec: ssExtraSpec(Backend[ssExtraSDK]{}, func(in *ssExtraSDK) (*ssExtraSDK, error) {
				return nil, notFound
			}),
		}
		plan := ssSectionModel{Extra: types.StringValue("configured")}
		prior := ssSectionModel{}
		diags := document.Write(context.Background(), "site-1", &plan, &ssSectionModel{}, &prior, "Updating")
		if !diags.HasError() {
			t.Fatal("expected today's default diagnostic, not silence")
		}
		got := diags.Errors()
		wantSummary := "Error Updating SS Probe Extra"
		if len(got) != 1 || got[0].Summary() != wantSummary {
			t.Errorf("diagnostics = %v, want a single %q summary (today's default)", diags, wantSummary)
		}
		if !strings.Contains(got[0].Detail(), notFound.Error()) {
			t.Errorf("detail = %q, want it to carry the backend's own not-found error %q",
				got[0].Detail(), notFound.Error())
		}
	})
}

// TestSpecSectionReadNotFoundStaysTodaysErrorSummary pins the primary's own
// not-found behaviour through the read-path change: routing the primary's
// Read through the same specDocumentRead machinery an Extra uses must not
// turn its not-found silent -- the primary has no OnNotFound of its own to
// opt into that, and today's diagnostic text must survive unchanged.
func TestSpecSectionReadNotFoundStaysTodaysErrorSummary(t *testing.T) {
	notFound := &ui.NotFoundError{Type: "SSProbe", Attr: "id", Value: "site-1"}
	section := SpecSection[ssModel, ssSectionModel, ssSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssAttrTypes(),
		Spec: ssSpec(Backend[ssSDK]{
			Read: func(context.Context, string, string) (*ssSDK, error) {
				return nil, notFound
			},
		}, nil),
	}

	name := "foo"
	plan := ssModel{Section: ssSectionObject(t, &name)}
	var out ssModel
	diags := section.Read(context.Background(), "site-1", &plan, &out)
	if !diags.HasError() {
		t.Fatal("expected a diagnostic; the primary has no OnNotFound to opt out of one")
	}
	got := diags.Errors()
	wantSummary := "Error Reading SS Probe"
	if len(got) != 1 || got[0].Summary() != wantSummary {
		t.Errorf("diagnostics = %v, want a single %q summary (today's text, unchanged)", diags, wantSummary)
	}
	if !strings.Contains(got[0].Detail(), notFound.Error()) {
		t.Errorf("detail = %q, want it to carry the backend's own error %q", got[0].Detail(), notFound.Error())
	}
}

// ssPartialModel is ssSectionModel's sibling for a partially-configured
// Extra: an Extra document (like usg_geo) maps TWO fields (A, B) of the
// SAME model, the same shape the four geo_ip_filtering_* attributes take
// against usgGeoKitSpec.
type ssPartialModel struct {
	Name types.String `tfsdk:"name"`
	A    types.String `tfsdk:"a"`
	B    types.String `tfsdk:"b"`
}

func ssPartialAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name": types.StringType,
		"a":    types.StringType,
		"b":    types.StringType,
	}
}

// ssPartialSDK stands in for the primary's own SDK struct -- Name only, the
// same shape settings.Usg has relative to its geo fields, which live on a
// wholly separate document (settings.SettingUsgGeoIPFiltering).
type ssPartialSDK struct {
	Name *string
}

type ssPartialPatch struct {
	Name ui.Opt[string] `json:"name,omitzero"`
}

func ssPartialSpec(backend Backend[ssPartialSDK], write func(*ssPartialSDK) (*ssPartialSDK, error)) Spec[ssPartialModel, ssPartialSDK] {
	return Spec[ssPartialModel, ssPartialSDK]{
		TypeName: "ss_partial_probe",
		Subject:  "SS Partial Probe",
		New:      func() *ssPartialSDK { return &ssPartialSDK{} },
		Fields: []Field[ssPartialModel, ssPartialSDK]{
			Patched(StringField[ssPartialModel, ssPartialSDK]{
				Wire:  "name",
				Model: func(m *ssPartialModel) *types.String { return &m.Name },
				SDK:   func(s *ssPartialSDK) **string { return &s.Name },
				Elide: KeepZero,
			}, func(p *ssPartialPatch) *ui.Opt[string] { return &p.Name }),
		},
		Backend: backend,
		Patch:   documentWrites[ssPartialModel, ssPartialSDK, ssPartialPatch](write),
	}
}

// ssPartialExtraSDK stands in for settings.SettingUsgGeoIPFiltering: two
// wire members on one document, enough to configure one and leave the
// other null -- usg_geo has four, but two is the minimum that reproduces
// the bug.
type ssPartialExtraSDK struct {
	A *string
	B *string
}

type ssPartialExtraPatch struct {
	A ui.Opt[string] `json:"a,omitzero"`
	B ui.Opt[string] `json:"b,omitzero"`
}

func ssPartialExtraSpec(backend Backend[ssPartialExtraSDK], write func(*ssPartialExtraSDK) (*ssPartialExtraSDK, error)) Spec[ssPartialModel, ssPartialExtraSDK] {
	return Spec[ssPartialModel, ssPartialExtraSDK]{
		TypeName: "ss_partial_probe_extra",
		Subject:  "SS Partial Probe Extra",
		New:      func() *ssPartialExtraSDK { return &ssPartialExtraSDK{} },
		Fields: []Field[ssPartialModel, ssPartialExtraSDK]{
			Patched(StringField[ssPartialModel, ssPartialExtraSDK]{
				Wire:  "a",
				Model: func(m *ssPartialModel) *types.String { return &m.A },
				SDK:   func(s *ssPartialExtraSDK) **string { return &s.A },
				Elide: KeepZero,
			}, func(p *ssPartialExtraPatch) *ui.Opt[string] { return &p.A }),
			Patched(StringField[ssPartialModel, ssPartialExtraSDK]{
				Wire:  "b",
				Model: func(m *ssPartialModel) *types.String { return &m.B },
				SDK:   func(s *ssPartialExtraSDK) **string { return &s.B },
				Elide: KeepZero,
			}, func(p *ssPartialExtraPatch) *ui.Opt[string] { return &p.B }),
		},
		Backend: backend,
		Patch:   documentWrites[ssPartialModel, ssPartialExtraSDK, ssPartialExtraPatch](write),
	}
}

// TestSpecSectionExtraFieldThePlanLeftNullStaysNullAfterWriteAndRead is
// final-review's Important 1, reproduced directly: an Extra document maps
// two fields of the section model (A, B), the same shape usg_geo's four
// geo_ip_filtering_* attributes take against usg's own 33. The plan sets
// only A; the Extra's own write still gets back BOTH fields in the
// controller's response, which is the whole document, so B must stay
// null both right after Write and after the follow-up Read Composite always
// runs next -- using the SAME plan Write just mutated, exactly as
// Composite.Create/Update do.
//
// Before the fix this fails both assertions with the review's own
// reproduction: b = "controller-b" (null=false) in both places, because
// AfterReceive ran before the Extra loop (so the Extra's own response
// merge undid the null it had just set) and Composite's follow-up Read
// then decoded its prior from that same wrong, non-null value.
func TestSpecSectionExtraFieldThePlanLeftNullStaysNullAfterWriteAndRead(t *testing.T) {
	section := SpecSection[ssModel, ssPartialModel, ssPartialSDK]{
		SectionName: "section",
		Get:         func(m *ssModel) *types.Object { return &m.Section },
		Set:         func(m *ssModel, o types.Object) { m.Section = o },
		AttrTypes:   ssPartialAttrTypes(),
		Spec: ssPartialSpec(Backend[ssPartialSDK]{
			Read: func(context.Context, string, string) (*ssPartialSDK, error) {
				return &ssPartialSDK{Name: new("server-name")}, nil
			},
		}, echo),
		Extra: []Document[ssPartialModel]{
			SpecDocument[ssPartialModel, ssPartialExtraSDK]{
				Spec: ssPartialExtraSpec(Backend[ssPartialExtraSDK]{
					Read: func(context.Context, string, string) (*ssPartialExtraSDK, error) {
						return &ssPartialExtraSDK{A: new("controller-a"), B: new("controller-b")}, nil
					},
				}, func(in *ssPartialExtraSDK) (*ssPartialExtraSDK, error) {
					// The controller's response carries every field this
					// document maps, whether or not the plan set it.
					return &ssPartialExtraSDK{A: in.A, B: new("controller-b")}, nil
				}),
			},
		},
		AfterReceive: func(_ context.Context, _ *ssPartialSDK, model *ssPartialModel, prior ssPartialModel) diag.Diagnostics {
			if prior.A.IsNull() || prior.A.IsUnknown() {
				model.A = types.StringNull()
			}
			if prior.B.IsNull() || prior.B.IsUnknown() {
				model.B = types.StringNull()
			}
			return nil
		},
	}

	object, diags := types.ObjectValue(ssPartialAttrTypes(), map[string]attr.Value{
		"name": types.StringValue("configured-name"),
		"a":    types.StringValue("configured-a"),
		"b":    types.StringNull(),
	})
	if diags.HasError() {
		t.Fatalf("build section: %v", diags)
	}

	plan := ssModel{Section: object}
	diags = section.Write(context.Background(), "site-1", &plan, nil, "Creating")
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}

	var afterWrite ssPartialModel
	diags = plan.Section.As(context.Background(), &afterWrite, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		t.Fatalf("decode written-back section: %v", diags)
	}
	if !afterWrite.B.IsNull() {
		t.Errorf("after Write: b = %q (null=%v), want null -- the plan never set it, but the "+
			"Extra's own response echoed the controller's value",
			afterWrite.B.ValueString(), afterWrite.B.IsNull())
	}

	// Read again, reusing the SAME plan Write just mutated for both the
	// plan and out arguments -- the shape Composite's Create/Update used
	// before composite.go was fixed to hand read() a copy of the original
	// plan instead (composite_test.go pins that half separately). Reusing
	// it here, even though Composite itself no longer does, proves the
	// kit-level fix alone -- AfterReceive running once, after the Extra
	// loop -- is enough to keep b null without leaning on the Composite
	// fix too.
	diags = section.Read(context.Background(), "site-1", &plan, &plan)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	var afterRead ssPartialModel
	diags = plan.Section.As(context.Background(), &afterRead, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		t.Fatalf("decode read section: %v", diags)
	}
	if !afterRead.B.IsNull() {
		t.Errorf("after the follow-up Read: b = %q (null=%v), want null",
			afterRead.B.ValueString(), afterRead.B.IsNull())
	}
}
