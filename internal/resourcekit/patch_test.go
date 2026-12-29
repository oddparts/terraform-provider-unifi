package resourcekit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

type patchModel struct {
	Text   types.String
	Flag   types.Bool
	Count  types.Int64
	Tags   types.Set
	Secret types.String
	Hidden types.String
}

type patchSDK struct {
	Text   *string  `json:"text,omitempty"`
	Flag   *bool    `json:"flag"`
	Count  *int64   `json:"count,omitempty"`
	Tags   []string `json:"tags,omitempty"`
	Secret *string  `json:"x_secret,omitempty"`
}

type patchBody struct {
	Text   ui.Opt[string]      `json:"text,omitzero"`
	Flag   ui.Opt[bool]        `json:"flag,omitzero"`
	Count  ui.Opt[int64]       `json:"count,omitzero"`
	Tags   ui.OptSlice[string] `json:"tags,omitzero"`
	Secret ui.Opt[string]      `json:"x_secret,omitzero"`
}

func patchedText(removed ...Clear) Field[patchModel, patchSDK] {
	return Patched(StringField[patchModel, patchSDK]{
		Wire:  "text",
		Model: func(m *patchModel) *types.String { return &m.Text },
		SDK:   func(s *patchSDK) **string { return &s.Text },
		Elide: NullZero,
	}, func(p *patchBody) *ui.Opt[string] { return &p.Text }, removed...)
}

// withheldText writes nothing for "", as a member whose empty value the
// controller refuses does.
func withheldText(removed ...Clear) Field[patchModel, patchSDK] {
	return Patched(StringField[patchModel, patchSDK]{
		Wire:      "text",
		Model:     func(m *patchModel) *types.String { return &m.Text },
		SDK:       func(s *patchSDK) **string { return &s.Text },
		WriteWhen: func(m *patchModel) bool { return m.Text.ValueString() != "" && m.Text.ValueString() != "never" },
	}, func(p *patchBody) *ui.Opt[string] { return &p.Text }, removed...)
}

func refusedEmptyText(removed ...Clear) Field[patchModel, patchSDK] {
	return Patched(StringLikePtrField[patchModel, patchSDK, types.String]{
		Wire:  "text",
		Model: func(m *patchModel) *types.String { return &m.Text },
		SDK:   func(s *patchSDK) **string { return &s.Text },
	}, func(p *patchBody) *ui.Opt[string] { return &p.Text }, removed...)
}

func patchedCount(omitZero bool) Field[patchModel, patchSDK] {
	return Patched(Int64PtrField[patchModel, patchSDK]{
		Wire:     "count",
		Model:    func(m *patchModel) *types.Int64 { return &m.Count },
		SDK:      func(s *patchSDK) **int64 { return &s.Count },
		OmitZero: omitZero,
	}, func(p *patchBody) *ui.Opt[int64] { return &p.Count })
}

func patchedFlag() Field[patchModel, patchSDK] {
	return Patched(BoolField[patchModel, patchSDK]{
		Wire:  "flag",
		Model: func(m *patchModel) *types.Bool { return &m.Flag },
		SDK:   func(s *patchSDK) **bool { return &s.Flag },
	}, func(p *patchBody) *ui.Opt[bool] { return &p.Flag })
}

func patchedFlagPtr() Field[patchModel, patchSDK] {
	return Patched(BoolPtrField[patchModel, patchSDK]{
		Wire:  "flag",
		Model: func(m *patchModel) *types.Bool { return &m.Flag },
		SDK:   func(s *patchSDK) **bool { return &s.Flag },
	}, func(p *patchBody) *ui.Opt[bool] { return &p.Flag })
}

func patchedTags(removed ...Clear) Field[patchModel, patchSDK] {
	return PatchedSlice(StringSetField[patchModel, patchSDK]{
		Wire:  "tags",
		Model: func(m *patchModel) *types.Set { return &m.Tags },
		SDK:   func(s *patchSDK) *[]string { return &s.Tags },
	}, func(p *patchBody) *ui.OptSlice[string] { return &p.Tags }, removed...)
}

func secretField() SecretField[patchModel, patchSDK, patchBody] {
	return SecretField[patchModel, patchSDK, patchBody]{
		Wire:      "x_secret",
		Model:     func(m *patchModel) *types.String { return &m.Secret },
		WriteOnly: func(m *patchModel) *types.String { return &m.Hidden },
		SDK:       func(s *patchSDK) **string { return &s.Secret },
		Patch:     func(p *patchBody) *ui.Opt[string] { return &p.Secret },
		InUse:     func(s *patchSDK) bool { return util.OrZero(s.Flag) },
	}
}

func patchSpec(fields ...Field[patchModel, patchSDK]) Spec[patchModel, patchSDK] {
	return Spec[patchModel, patchSDK]{
		TypeName: "probe", Fields: fields, Patch: PatchBackend[patchModel, patchSDK, patchBody]{},
	}
}

func tagSet(tags ...string) types.Set {
	values := make([]attr.Value, len(tags))
	for i, tag := range tags {
		values[i] = types.StringValue(tag)
	}
	return types.SetValueMust(types.StringType, values)
}

func TestPatchedWrites(t *testing.T) {
	noTags := types.SetNull(types.StringType)
	for name, tc := range map[string]struct {
		field       Field[patchModel, patchSDK]
		plan, prior *patchModel
		want        string
	}{
		"a value":                {patchedText(), &patchModel{Text: types.StringValue("a")}, &patchModel{}, `{"text":"a"}`},
		"never set":              {patchedText(ClearDelete), &patchModel{}, &patchModel{}, `{}`},
		"unset with nothing":     {patchedText(), &patchModel{}, &patchModel{Text: types.StringValue("a")}, `{}`},
		"unset with zero":        {patchedText(ClearZero), &patchModel{}, &patchModel{Text: types.StringValue("a")}, `{"text":""}`},
		"unset with null":        {patchedText(ClearNull), &patchModel{}, &patchModel{Text: types.StringValue("a")}, `{"text":null}`},
		"empty and withheld":     {withheldText(ClearNull), &patchModel{Text: types.StringValue("")}, &patchModel{Text: types.StringValue("a")}, `{"text":null}`},
		"withheld with nothing":  {withheldText(), &patchModel{Text: types.StringValue("")}, &patchModel{Text: types.StringValue("a")}, `{}`},
		"set and withheld":       {withheldText(ClearNull), &patchModel{Text: types.StringValue("never")}, &patchModel{Text: types.StringValue("a")}, `{}`},
		"unknown on an update":   {patchedText(ClearNull), &patchModel{Text: types.StringUnknown()}, &patchModel{Text: types.StringValue("a")}, `{}`},
		"unknown on a create":    {patchedText(), &patchModel{Text: types.StringUnknown()}, nil, `{}`},
		"empty":                  {patchedText(ClearNull), &patchModel{Text: types.StringValue("")}, &patchModel{Text: types.StringValue("a")}, `{"text":""}`},
		"empty on a create":      {patchedText(ClearNull), &patchModel{Text: types.StringValue("")}, nil, `{"text":""}`},
		"empty is refused":       {refusedEmptyText(), &patchModel{Text: types.StringValue("")}, &patchModel{Text: types.StringValue("a")}, `{}`},
		"empty is refused, null": {refusedEmptyText(ClearNull), &patchModel{Text: types.StringValue("")}, &patchModel{Text: types.StringValue("a")}, `{"text":null}`},
		"no bool on a create":    {patchedFlag(), &patchModel{Flag: types.BoolUnknown()}, nil, `{}`},
		"no *bool on a create":   {patchedFlagPtr(), &patchModel{Flag: types.BoolUnknown()}, nil, `{}`},
		"no number on a create":  {patchedCount(false), &patchModel{Count: types.Int64Unknown()}, nil, `{}`},
		"a zero":                 {patchedCount(false), &patchModel{Count: types.Int64Value(0)}, &patchModel{}, `{"count":0}`},
		"a zero that is refused": {patchedCount(true), &patchModel{Count: types.Int64Value(0)}, &patchModel{Count: types.Int64Value(5)}, `{"count":null}`},
		"refused over nothing":   {patchedCount(true), &patchModel{Count: types.Int64Value(0)}, &patchModel{}, `{}`},
		"refused on a create":    {patchedCount(true), &patchModel{Count: types.Int64Value(0)}, nil, `{}`},
		"a set":                  {patchedTags(), &patchModel{Tags: tagSet("a")}, &patchModel{Tags: noTags}, `{"tags":["a"]}`},
		"an empty set":           {patchedTags(), &patchModel{Tags: tagSet()}, &patchModel{Tags: tagSet("a")}, `{"tags":[]}`},
		"an unset set":           {patchedTags(ClearZero), &patchModel{Tags: noTags}, &patchModel{Tags: tagSet("a")}, `{"tags":[]}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, diags := patchSpec(tc.field).PatchBody(t.Context(), tc.plan, tc.prior)
			if diags.HasError() {
				t.Fatal(diags)
			}
			body, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if string(body) != tc.want {
				t.Errorf("wrote %s, want %s", body, tc.want)
			}
		})
	}
}

func TestPatchedDeleteRemovesTheKey(t *testing.T) {
	field, ok := patchedText(ClearDelete).(PatchField[patchModel, patchSDK, patchBody])
	if !ok {
		t.Fatal("a patched field does not write a patch")
	}
	var p patchBody
	field.Apply(t.Context(), Change[patchModel]{
		Plan: &patchModel{}, Next: &patchModel{}, Prior: &patchModel{Text: types.StringValue("a")},
	}, &p)
	if p.Text != ui.Delete[string]() {
		t.Errorf("text = %+v, want a delete", p.Text)
	}
}

func TestPatchProblems(t *testing.T) {
	wrongMember := Patched(StringField[patchModel, patchSDK]{
		Wire:  "text",
		Model: func(m *patchModel) *types.String { return &m.Text },
		SDK:   func(s *patchSDK) **string { return &s.Text },
	}, func(p *patchBody) *ui.Opt[string] { return &p.Secret })
	unwrapped := BoolField[patchModel, patchSDK]{
		Wire:  "flag",
		Model: func(m *patchModel) *types.Bool { return &m.Flag },
		SDK:   func(s *patchSDK) **bool { return &s.Flag },
	}
	unknownWire := CustomField[patchModel, patchSDK, patchBody]{Wires: []string{"count", "conut"}}
	problems := strings.Join(patchSpec(
		wrongMember, unwrapped, unknownWire, patchedText(), secretField(),
		ReadOnly[patchModel, patchSDK](unwrapped),
	).PatchProblems(), "\n")
	for _, want := range []string{`"text" writes "x_secret"`, `"flag" does not write`, `"conut" is not a member`} {
		if !strings.Contains(problems, want) {
			t.Errorf("no problem says %s:\n%s", want, problems)
		}
	}
	if got := strings.Count(problems, "\n") + 1; got != 3 {
		t.Errorf("%d problems, want 3:\n%s", got, problems)
	}
	if got := (Spec[patchModel, patchSDK]{TypeName: "bare"}).PatchProblems(); len(got) != 1 {
		t.Errorf("a spec with no Patch reports %v, want one problem", got)
	}
}

// A provider's own patch embeds the SDK's.
func TestPatchProblemsOfAnEmbeddedPatch(t *testing.T) {
	type PatchBody = patchBody
	type wider struct {
		PatchBody
		Extra []string `json:"extra,omitempty"`
	}
	fields := []Field[patchModel, patchSDK]{
		Patched(StringField[patchModel, patchSDK]{
			Wire:  "text",
			Model: func(m *patchModel) *types.String { return &m.Text },
			SDK:   func(s *patchSDK) **string { return &s.Text },
		}, func(p *wider) *ui.Opt[string] { return &p.Text }),
		CustomField[patchModel, patchSDK, wider]{Wires: []string{"extra"}},
	}
	if got := (PatchBackend[patchModel, patchSDK, wider]{}).problems("thing", fields); len(got) > 0 {
		t.Errorf("problems = %v, want none", got)
	}
}

func TestSecretFieldWrite(t *testing.T) {
	value, null := types.StringValue, types.StringNull()
	for name, tc := range map[string]struct {
		plan, config patchModel
		want         ui.Opt[string]
	}{
		"plain":      {patchModel{Secret: value("p"), Hidden: null}, patchModel{Secret: value("p")}, ui.Set("p")},
		"write-only": {patchModel{}, patchModel{Hidden: value("w")}, ui.Set("w")},
		"neither":    {patchModel{}, patchModel{}, ui.Opt[string]{}},
		"unknown":    {patchModel{Secret: types.StringUnknown()}, patchModel{}, ui.Opt[string]{}},
	} {
		t.Run(name, func(t *testing.T) {
			var p patchBody
			secretField().Apply(t.Context(), Change[patchModel]{Config: &tc.config, Plan: &tc.plan}, &p)
			if p.Secret != tc.want {
				t.Errorf("wrote %+v, want %+v", p.Secret, tc.want)
			}
		})
	}
}

func TestSecretFieldRead(t *testing.T) {
	value, null := types.StringValue, types.StringNull()
	for name, tc := range map[string]struct {
		known    types.String
		held     string
		inUse    bool
		imported bool
		written  bool
		want     types.String
	}{
		"reported":                         {known: value("old"), held: "new", inUse: true, want: value("new")},
		"withheld":                         {known: value("old"), inUse: true, want: value("old")},
		"withheld from the write's answer": {known: value("old"), written: true, want: value("old")},
		"no longer used":                   {known: value("old"), want: null},
		"managed write-only":               {known: null, held: "new", inUse: true, want: null},
		"imported":                         {known: null, held: "new", inUse: true, imported: true, want: value("new")},
		"imported and left over":           {known: null, held: "new", imported: true, want: null},
		"imported and withheld":            {known: null, inUse: true, imported: true, want: null},
	} {
		t.Run(name, func(t *testing.T) {
			model := patchModel{Hidden: value("w")}
			secretField().receive(t.Context(), &patchSDK{Secret: new(tc.held), Flag: new(tc.inUse)}, Received[patchModel]{
				Known: patchModel{Secret: tc.known}, Imported: tc.imported, Written: tc.written,
			}, &model)
			if !model.Secret.Equal(tc.want) || !model.Hidden.IsNull() {
				t.Errorf("read %v and write-only %v, want %v and null", model.Secret, model.Hidden, tc.want)
			}
		})
	}
}

func TestSecretFieldKeepsAnUnreportedSecret(t *testing.T) {
	known := patchModel{Secret: types.StringValue("known")}
	var model patchModel
	secretField().receive(t.Context(), &patchSDK{Flag: new(true)}, Received[patchModel]{Known: known}, &model)
	if model.Secret.ValueString() != "known" {
		t.Errorf("read %v, want the known secret", model.Secret)
	}
}

func TestExtendRunsAfterTheField(t *testing.T) {
	inner, ok := patchedText().(PatchField[patchModel, patchSDK, patchBody])
	if !ok {
		t.Fatal("a patched field does not write a patch")
	}
	field := Extend(inner,
		func(_ context.Context, _ Change[patchModel], p *patchBody) diag.Diagnostics {
			text, _ := p.Text.Get()
			p.Text = ui.Set(text + "!")
			return nil
		},
		func(_ context.Context, _ *patchSDK, _ Received[patchModel], m *patchModel) diag.Diagnostics {
			m.Text = types.StringValue(m.Text.ValueString() + "?")
			return nil
		})
	body, _ := patchSpec(field).PatchBody(t.Context(), &patchModel{Text: types.StringValue("a")}, nil)
	if body["text"] != "a!" {
		t.Errorf("wrote %v, want a!", body["text"])
	}
	var model patchModel
	field.ToModel(t.Context(), &patchSDK{Text: new("a")}, &model)
	if model.Text.ValueString() != "a?" {
		t.Errorf("read %v, want a?", model.Text)
	}
}

func TestFillUnknown(t *testing.T) {
	object := func(a, b attr.Value) types.Object {
		return types.ObjectValueMust(map[string]attr.Type{"a": types.StringType, "b": types.StringType},
			map[string]attr.Value{"a": a, "b": b})
	}
	text := func(s string) attr.Value { return types.StringValue(s) }
	unknown, null := types.StringUnknown(), types.StringNull()
	for name, tc := range map[string]struct{ prior, planned, want attr.Value }{
		"known":           {text("a"), text("b"), text("b")},
		"null":            {text("a"), null, null},
		"unknown":         {text("a"), unknown, text("a")},
		"a member":        {object(text("a"), text("b")), object(unknown, null), object(text("a"), null)},
		"no prior object": {types.ObjectNull(object(null, null).AttributeTypes(t.Context())), object(unknown, null), object(unknown, null)},
	} {
		if got := fillUnknown(tc.prior, tc.planned); !got.Equal(tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// A computed member follows the element its keys name.
func TestFillPlannedPairsElementsByKey(t *testing.T) {
	type listModel struct {
		Items types.List `tfsdk:"items"`
	}
	itemType := types.ObjectType{AttrTypes: map[string]attr.Type{"on": types.StringType, "secret": types.StringType}}
	item := func(on, secret attr.Value) attr.Value {
		return types.ObjectValueMust(itemType.AttrTypes, map[string]attr.Value{"on": on, "secret": secret})
	}
	text := func(s string) attr.Value { return types.StringValue(s) }
	unknown := types.StringUnknown()
	a, b := item(text("a"), text("secret-a")), item(text("b"), text("secret-b"))
	planned := func(on string) attr.Value { return item(text(on), unknown) }
	for name, tc := range map[string]struct{ prior, planned, want []attr.Value }{
		"reordered":     {[]attr.Value{a, b}, []attr.Value{planned("b"), planned("a")}, []attr.Value{b, a}},
		"one added":     {[]attr.Value{a}, []attr.Value{planned("b"), planned("a")}, []attr.Value{planned("b"), a}},
		"one removed":   {[]attr.Value{a, b}, []attr.Value{planned("b")}, []attr.Value{b}},
		"repointed":     {[]attr.Value{a}, []attr.Value{planned("b")}, []attr.Value{planned("b")}},
		"planned twice": {[]attr.Value{a, b}, []attr.Value{planned("a"), planned("a")}, []attr.Value{planned("a"), planned("a")}},
		"key undecided": {[]attr.Value{a}, []attr.Value{item(unknown, text("new"))}, []attr.Value{item(text("a"), text("new"))}},
	} {
		spec := Spec[listModel, patchSDK]{ElementKeys: map[string][]string{"items": {"on"}}}
		got := spec.fillPlanned(
			&listModel{Items: types.ListValueMust(itemType, tc.planned)},
			&listModel{Items: types.ListValueMust(itemType, tc.prior)})
		if want := types.ListValueMust(itemType, tc.want); !got.Items.Equal(want) {
			t.Errorf("%s: %v, want %v", name, got.Items, want)
		}
	}
}

// A model may hold a member the schema does not have.
func TestFillPlannedSkipsUnexportedMembers(t *testing.T) {
	type model struct {
		Text types.String `tfsdk:"text"`
		site types.String
	}
	got := Spec[model, patchSDK]{}.fillPlanned(
		&model{Text: types.StringUnknown(), site: types.StringValue("a")}, &model{Text: types.StringValue("kept")})
	if got.Text.ValueString() != "kept" || got.site.ValueString() != "a" {
		t.Errorf("filled %+v", got)
	}
}

func TestReconcile(t *testing.T) {
	object := func(a attr.Value) types.Object {
		return types.ObjectValueMust(map[string]attr.Type{"a": types.StringType}, map[string]attr.Value{"a": a})
	}
	text, null := types.StringValue, types.StringNull()
	for name, tc := range map[string]struct{ known, answer, want attr.Value }{
		"changed":                    {text("a"), text("b"), text("b")},
		"dropped":                    {text("a"), null, null},
		"a dropped zero":             {types.BoolValue(false), types.BoolNull(), types.BoolValue(false)},
		"a dropped true":             {types.BoolValue(true), types.BoolNull(), types.BoolNull()},
		"unset, answered empty":      {null, text(""), text("")},
		"unset member, answered":     {object(null), object(text("b")), object(text("b"))},
		"unset member, empty":        {object(null), object(text("")), object(null)},
		"decided by the controller":  {types.StringUnknown(), text("b"), text("b")},
		"an empty set, absent":       {tagSet(), types.SetNull(types.StringType), tagSet()},
		"a set with another member":  {tagSet("a"), tagSet("a", "b"), tagSet("a", "b")},
		"another spelling of a time": {timetypes.NewGoDurationValueFromStringMust("60s"), timetypes.NewGoDurationValueFromStringMust("1m0s"), timetypes.NewGoDurationValueFromStringMust("60s")},
	} {
		if got := reconcile(t.Context())(tc.known, tc.answer); !got.Equal(tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestUnmet(t *testing.T) {
	str := func(v any) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	set := func(v ...string) tftypes.Value {
		values := make([]tftypes.Value, len(v))
		for i, s := range v {
			values[i] = str(s)
		}
		return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, values)
	}
	object := func(a, tags tftypes.Value) tftypes.Value {
		return tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
			"a": tftypes.String, "tags": tftypes.Set{ElementType: tftypes.String},
		}}, map[string]tftypes.Value{"a": a, "tags": tags})
	}
	for name, tc := range map[string]struct {
		plan, state tftypes.Value
		want        string
	}{
		"kept":               {object(str("a"), set("x", "y")), object(str("a"), set("y", "x")), ""},
		"unknown":            {object(str(tftypes.UnknownValue), set()), object(str("b"), set()), ""},
		"changed":            {object(str("a"), set()), object(str("b"), set()), "a"},
		"dropped":            {object(str("a"), set()), object(str(nil), set()), "a"},
		"set by nobody":      {object(str(nil), set()), object(str("b"), set()), "a"},
		"another set member": {object(str("a"), set("x")), object(str("a"), set("y")), "tags"},
	} {
		var got []string
		for _, at := range Unmet(tc.plan, tc.state) {
			got = append(got, dottedPath(at))
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%s: %v, want %q", name, got, tc.want)
		}
	}
}

// A settings section takes what the controller answered with, never the plan,
// and one that plans nothing sends nothing.
func TestSpecDocumentWritesThePatch(t *testing.T) {
	var sent []string
	spec := patchSpec(patchedText(), patchedCount(false))
	spec.Patch = PatchBackend[patchModel, patchSDK, patchBody]{
		Patch: func(_ context.Context, _, _ string, p *patchBody) (*patchSDK, error) {
			body, err := json.Marshal(p)
			sent = append(sent, string(body))
			if p.Text.IsZero() {
				return nil, &ui.NotFoundError{}
			}
			return &patchSDK{}, err
		},
	}
	doc := SpecDocument[patchModel, patchSDK]{
		Spec: spec,
		OnWriteNotFound: func(error) diag.Diagnostics {
			return diag.Diagnostics{diag.NewErrorDiagnostic("absent", "")}
		},
	}
	write := func(plan, state *patchModel) diag.Diagnostics {
		return doc.Write(t.Context(), "default", plan, state, "Updating")
	}

	if diags := write(&patchModel{Text: types.StringUnknown()}, &patchModel{}); diags.HasError() || sent != nil {
		t.Errorf("a plan that sets nothing sent %v (%v), want no request", sent, diags)
	}
	var state patchModel
	if diags := write(&patchModel{Text: types.StringValue("a")}, &state); diags.HasError() {
		t.Fatal(diags)
	}
	if len(sent) != 1 || sent[0] != `{"text":"a"}` {
		t.Errorf("sent %v, want the planned member alone", sent)
	}
	if !state.Text.IsNull() {
		t.Errorf("text = %s, want null: the controller did not keep it", state.Text)
	}
	diags := write(&patchModel{Count: types.Int64Value(1)}, &state)
	if len(diags) != 1 || diags[0].Summary() != "absent" {
		t.Errorf("a section that does not exist gave %v, want the document's own diagnostics", diags)
	}
}

// A section keeps a configured zero the controller reports by leaving it out.
func TestSpecSectionKeepsAZeroReportedAsAbsent(t *testing.T) {
	type counted struct {
		Count types.Int64 `tfsdk:"count"`
	}
	type whole struct{ Section types.Object }
	attrTypes := map[string]attr.Type{"count": types.Int64Type}
	section := SpecSection[whole, counted, patchSDK]{
		Get:       func(w *whole) *types.Object { return &w.Section },
		Set:       func(w *whole, o types.Object) { w.Section = o },
		AttrTypes: attrTypes,
		Spec: Spec[counted, patchSDK]{
			Fields: []Field[counted, patchSDK]{Int64PtrField[counted, patchSDK]{
				Wire:  "count",
				Model: func(m *counted) *types.Int64 { return &m.Count },
				SDK:   func(s *patchSDK) **int64 { return &s.Count },
			}},
			Patch: PatchBackend[counted, patchSDK, patchBody]{},
			Backend: Backend[patchSDK]{
				Read: func(context.Context, string, string) (*patchSDK, error) { return &patchSDK{}, nil },
			},
		},
	}
	plan := whole{types.ObjectValueMust(attrTypes, map[string]attr.Value{"count": types.Int64Value(0)})}
	var out whole
	if diags := section.Read(t.Context(), "default", &plan, &out); diags.HasError() {
		t.Fatal(diags)
	}
	if got := out.Section.Attributes()["count"]; !got.Equal(types.Int64Value(0)) {
		t.Errorf("count = %s, want 0", got)
	}
}

// A nested patch says Delete for each member without a value, which on a
// create is one to leave out.
func TestCreateFromLeavesOutDeletes(t *testing.T) {
	type nested struct {
		Kept    ui.Opt[string] `json:"kept,omitzero"`
		Dropped ui.Opt[string] `json:"dropped,omitzero"`
	}
	type body struct {
		Text   ui.Opt[string] `json:"text,omitzero"`
		Nested ui.Opt[nested] `json:"nested,omitzero"`
	}
	type object struct {
		Text   string
		Nested map[string]string
	}
	var got *object
	create := CreateFrom[patchModel, object, body](func(_ context.Context, _ string, in *object) (*object, error) {
		got = in
		return in, nil
	})
	patch := body{Text: ui.Delete[string](), Nested: ui.Set(nested{Kept: ui.Set("a"), Dropped: ui.Delete[string]()})}
	if _, err := create(t.Context(), "default", Change[patchModel]{}, &patch); err != nil {
		t.Fatal(err)
	}
	if got.Text != "" || len(got.Nested) != 1 || got.Nested["kept"] != "a" {
		t.Errorf("created %+v, want only nested.kept", *got)
	}
}
