package providercompiler

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

var vpnClientBranch = map[string]string{"purpose": "vpn-client", "vpn_type": "wireguard-client"}

// networkFacts is one release of a polymorphic Network whose UI sends fields
// on several kinds of network, only some of them the VPN client's.
func networkFacts(uiSends map[string][]map[string]string) behaviorFacts {
	return behaviorFacts{
		Discarded: map[string][]string{polymorphicNetworkStruct: {"dropped"}},
		Writes: map[string]behaviorWrites{polymorphicNetworkStruct: {
			Branches: []string{
				"purpose=corporate",
				"purpose=remote-user-vpn,vpn_type=wireguard-server",
				"purpose=vpn-client,vpn_type=wireguard-client,wireguard_client_mode=file",
				"purpose=vpn-client,vpn_type=wireguard-client,wireguard_client_mode=manual",
			},
		}},
		UISendsWhen: map[string]map[string][]map[string]string{polymorphicNetworkStruct: uiSends},
	}
}

func networkSource(fields ...string) projection {
	source := leadStruct(polymorphicNetworkStruct)
	for _, name := range append([]string{"purpose", "vpn_type"}, fields...) {
		source.Lead.Fields = append(source.Lead.Fields, meta.FieldMeta{Wire: name, Type: "string"})
	}
	return source
}

// A UI condition belongs to the surface when all its pairs hold on a branch
// the surface spans: its own fixed pairs, or a measured branch extending them.
func TestUISendsOnMatchesAConditionWithinTheSurfaceBranch(t *testing.T) {
	facts := networkFacts(map[string][]map[string]string{
		"vpn_only":        {{"vpn_type": "wireguard-client"}},
		"manual_only":     {{"vpn_type": "wireguard-client", "wireguard_client_mode": "manual"}},
		"server_only":     {{"vpn_type": "wireguard-server"}},
		"either":          {{"vpn_type": "wireguard-server"}, {"vpn_type": "wireguard-client", "wireguard_client_mode": "file"}},
		"unmeasured_mode": {{"vpn_type": "wireguard-client", "wireguard_client_mode": "import"}},
		"corporate":       {{"purpose": "corporate"}},
	})
	tests := map[string][]string{
		"vpn_only":        {"vpn_type=wireguard-client"},
		"manual_only":     {"vpn_type=wireguard-client,wireguard_client_mode=manual"},
		"server_only":     nil,
		"either":          {"vpn_type=wireguard-client,wireguard_client_mode=file"},
		"unmeasured_mode": nil,
		"corporate":       nil,
		"unlisted":        nil,
	}
	for path, want := range tests {
		got, err := uiSendsOn(facts, polymorphicNetworkStruct, vpnClientBranch, path)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("uiSendsOn(%q) = %v, want %v", path, got, want)
		}
	}
	if got, _ := uiSendsOn(facts, polymorphicNetworkStruct, nil, "vpn_only"); got != nil {
		t.Errorf("a surface that declares no branch matched %v; belonging needs a branch to match against", got)
	}
}

// The fact is positive only: a listed field takes the ui_sends_when reason
// (naming the releases when not every one lists it), an unlisted field stays
// belongs: unmeasured, and a stronger fact keeps its own reason.
func TestDeriveOmissionReasonsReplacesBelongsUnmeasuredWhereTheUISendsIt(t *testing.T) {
	source := networkSource("everywhere", "newest_only", "unlisted", "dropped")
	floor := networkFacts(map[string][]map[string]string{
		"everywhere": {{"vpn_type": "wireguard-client"}},
		"dropped":    {{"vpn_type": "wireguard-client"}},
	})
	current := networkFacts(map[string][]map[string]string{
		"everywhere":  {{"vpn_type": "wireguard-client", "wireguard_client_mode": "manual"}},
		"newest_only": {{"vpn_type": "wireguard-client"}},
		"dropped":     {{"vpn_type": "wireguard-client"}},
	})
	releases := []behaviorRelease{release("10.6.109", floor), release("11.0.104", current)}

	got, err := deriveOmissionReasons([]string{"everywhere", "newest_only", "unlisted", "dropped"},
		source, vpnClientBranch, releases)
	if err != nil {
		t.Fatal(err)
	}
	want := []omittedMapping{
		{StructuralName: "dropped", Reason: reasonDiscarded},
		{StructuralName: "everywhere", Reason: reasonBelongsUISends, Branches: []string{
			"vpn_type=wireguard-client", "vpn_type=wireguard-client,wireguard_client_mode=manual",
		}},
		{
			StructuralName: "newest_only", Reason: reasonBelongsUISends,
			Branches: []string{"vpn_type=wireguard-client"}, Releases: []string{"11.0.104"},
		},
		{StructuralName: "unlisted", Reason: reasonBelongsUnmeasured},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deriveOmissionReasons() =\n%+v\nwant\n%+v", got, want)
	}

	notices := belongingNotices("unifi_vpn_client", got)
	if len(notices) != 2 || !strings.Contains(notices[0], `"everywhere"`) || !strings.Contains(notices[1], `"newest_only"`) {
		t.Errorf("belongingNotices() = %q, want one per ui_sends_when row", notices)
	}
}

func TestCheckSurfaceBranchRefusesABranchTheFactsCannotPlace(t *testing.T) {
	releases := []behaviorRelease{release("11.0.104", networkFacts(nil))}
	tests := map[string]struct {
		branch map[string]string
		want   string
	}{
		"unknown wire":   {map[string]string{"purpose": "vpn-client", "flavour": "x"}, `"flavour"`},
		"empty value":    {map[string]string{"purpose": ""}, "no value"},
		"no such branch": {map[string]string{"purpose": "vpn-client", "vpn_type": "openvpn-client"}, "matches no branch"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := checkSurfaceBranch(test.branch, networkSource(), releases)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("checkSurfaceBranch() error = %v, want it to mention %s", err, test.want)
			}
		})
	}
	for _, branch := range []map[string]string{nil, vpnClientBranch, {"purpose": "corporate"}} {
		if err := checkSurfaceBranch(branch, networkSource(), releases); err != nil {
			t.Errorf("checkSurfaceBranch(%v) = %v, want a branch the facts place accepted", branch, err)
		}
	}
}

// End to end: the policy's branch reaches the report and the notices, and a
// branch naming nothing measured refuses the compile.
func TestCompileDerivesBelongingFromThePolicyBranch(t *testing.T) {
	structsDocument := map[string]any{
		"resource": map[string]any{
			"name": "unifi_vpn_client", "struct": polymorphicNetworkStruct,
			"fields": []any{
				map[string]any{"name": "name", "type": "string"},
				map[string]any{"name": "purpose", "type": "string"},
				map[string]any{"name": "sent", "type": "string"},
				map[string]any{"name": "vpn_type", "type": "string"},
			},
		},
	}
	policyDocument := func(branch map[string]string) map[string]any {
		return map[string]any{
			"format_version": 1,
			"surface_kind":   string(ManagedResource),
			"resource":       "unifi_vpn_client",
			"description":    "",
			"branch":         branch,
			"fields": []any{map[string]any{
				"structural_name": "name", "terraform_name": "name", "disposition": "managed",
				"attribute": map[string]any{"computed_optional_required": "optional"},
			}},
			"omitted":        []any{"purpose", "sent", "vpn_type"},
			"provider_owned": []any{},
		}
	}
	behavior := testBehaviorReleases(t, map[string]any{
		"controller_version": "11.0.104",
		"writes": map[string]any{polymorphicNetworkStruct: map[string]any{
			"branches": []string{"purpose=vpn-client,vpn_type=wireguard-client,wireguard_client_mode=manual"},
		}},
	})
	behavior[0].facts.UISendsWhen = map[string]map[string][]map[string]string{
		polymorphicNetworkStruct: {"sent": {{"vpn_type": "wireguard-client"}}},
	}

	result, err := compileFixture(t, fixture{
		Structs:  mustJSON(t, structsDocument),
		Policy:   mustJSON(t, policyDocument(vpnClientBranch)),
		Behavior: behavior,
	})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	var sent omittedMapping
	for _, row := range report.Omitted {
		if row.StructuralName == "sent" {
			sent = row
		}
	}
	if sent.Reason != reasonBelongsUISends || !slices.Equal(sent.Branches, []string{"vpn_type=wireguard-client"}) {
		t.Errorf("sent = %+v, want the ui_sends_when reason", sent)
	}
	if !slices.ContainsFunc(result.Notices, func(n string) bool { return strings.Contains(n, `"sent"`) }) {
		t.Errorf("notices = %q, want one naming the omitted field the UI sends", result.Notices)
	}

	_, err = compileFixture(t, fixture{
		Structs:  mustJSON(t, structsDocument),
		Policy:   mustJSON(t, policyDocument(map[string]string{"purpose": "corporate"})),
		Behavior: behavior,
	})
	if err == nil || !strings.Contains(err.Error(), "matches no branch") {
		t.Fatalf("Compile() with an unmeasured branch error = %v, want a refusal", err)
	}
}
