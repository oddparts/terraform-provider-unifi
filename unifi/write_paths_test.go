package unifi

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// TestEveryKitWritePathIsClassified pins, per kit-served surface, whether
// its create masks unset fields (CreateFields) or sends a whole object.
// Update has only ever had one shape since Backend.Update (the whole-object
// write) was removed: every kit surface updates through UpdateFields, a
// structural guarantee now rather than a convention to check. device is the
// only create that patches rather than creates, since it adopts an existing
// object rather than making one.
func TestEveryKitWritePathIsClassified(t *testing.T) {
	// nil is fine: only the closures' presence is inspected below, not called.
	var api *ui.ApiClient
	maskedCreate := map[string]bool{}
	var seen []string
	record := func(name string, create, createFields bool) {
		seen = append(seen, name)
		if create == createFields {
			t.Errorf("%s supplies %v for Create and %v for CreateFields; exactly one is "+
				"the contract, and both or neither is a surface whose create path nobody "+
				"can name", name, create, createFields)
		}
		maskedCreate[name] = createFields
	}

	{
		backend := apGroupKitBackend(api)
		record("ap_group", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := bgpKitBackend(api)
		record("bgp", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := clientKitBackend(api)
		record("client", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := clientQosRateKitBackend(api)
		record("client_qos_rate", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := contentFilteringKitBackend(api)
		record("content_filtering", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := deviceKitBackend(api)
		record("device", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := dhcpOptionKitBackend(api)
		record("dhcp_option", backend.Create != nil, backend.CreateFields != nil)
	}
	seen = append(seen, patchedSurface(t, dnsRecordKitSpec()))
	{
		backend := dpiAppKitBackend(api)
		record("dpi_app", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := dpiGroupKitBackend(api)
		record("dpi_group", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := dynamicDNSKitBackend(api)
		record("dynamic_dns", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := firewallGroupKitBackend(api)
		record("firewall_group", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := firewallPolicyKitBackend(api)
		record("firewall_policy", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := firewallRuleKitBackend(api)
		record("firewall_rule", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := firewallZoneKitBackend(api)
		record("firewall_zone", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := globalConfigNetworkKitBackend(api)
		record("global_config_network", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := hotspotOpKitBackend(api)
		record("hotspot_op", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := hotspotPackageKitBackend(api)
		record("hotspot_package", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := natKitBackend(api)
		record("nat", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := networkKitBackend(api)
		record("network", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := ospfRouterKitBackend(api)
		record("ospf_router", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := portForwardKitBackend(api)
		record("port_forward", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := portProfileKitBackend(api)
		record("port_profile", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := powerSupervisorKitBackend(api)
		record("power_supervisor", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := radiusProfileKitBackend(api)
		record("radius_profile", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := radiusUserKitBackend(api)
		record("radius_user", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := siteKitBackend(api)
		record("site", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := siteToSiteVPNKitBackend(api)
		record("site_to_site_vpn", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := staticRouteKitBackend(api)
		record("static_route", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := trafficRouteKitBackend(api)
		record("traffic_route", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := vpnClientKitBackend(api)
		record("vpn_client", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := vpnServerKitBackend(api)
		record("vpn_server", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := wanKitBackend(api)
		record("wan", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := wlanKitBackend(api)
		record("wlan", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := wlanGroupKitBackend(api)
		record("wlan_group", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := scheduleTaskKitBackend(api)
		record("schedule_task", backend.Create != nil, backend.CreateFields != nil)
	}
	{
		backend := wireguardPeerKitBackend(api, "")
		record("wireguard_peer", backend.Create != nil, backend.CreateFields != nil)
	}

	sort.Strings(seen)
	served := kitServedSurfaces(t)
	if len(seen) != len(served) {
		t.Errorf("classified %d write path(s) against %d kit-served surface(s); a surface "+
			"missing from this walk is one whose writes nobody has classified",
			len(seen), len(served))
	}

	// Pinned by name, not just count: a new adopting surface is a decision to
	// state, and device losing its patch is a regression either way.
	var patchingCreates []string
	for _, name := range seen {
		if maskedCreate[name] {
			patchingCreates = append(patchingCreates, name)
		}
	}
	sort.Strings(patchingCreates)
	// wan joined device here when it moved to the kit: its create POSTs a
	// whole new object first, but on a WanConfigurationForNetworkGroupAlreadyExists
	// conflict it adopts the existing WAN with a masked overlay, and only
	// CreateFields hands that path a mask (the plan's own) instead of
	// asserting unset plan fields to zero over the interface's live config.
	// global_config_network is a site singleton the SDK cannot create: its
	// create adopts the one stored object.
	want := []string{"device", "global_config_network", "wan"}
	if len(patchingCreates) != len(want) {
		t.Errorf("surfaces whose create is a patch = %v, want exactly %v; a create "+
			"that patches is one whose object the controller already holds, and that is a "+
			"claim about the surface rather than a style", patchingCreates, want)
	} else {
		for i, name := range patchingCreates {
			if name != want[i] {
				t.Errorf("patching create[%d] = %s, pinned as %s", i, name, want[i])
			}
		}
	}
}

// patchedSurface checks a surface that writes through an SDK patch, where
// every field names the patch member it sets, and returns its name.
func patchedSurface[M, S any](t *testing.T, spec resourcekit.Spec[M, S]) string {
	t.Helper()
	if spec.Patch == nil {
		t.Errorf("%s has no Patch", spec.TypeName)
	}
	for _, problem := range spec.PatchProblems() {
		t.Error(problem)
	}
	return spec.TypeName
}

// TestTheUnmaskedHandWrittenSurfacesAreTheOnesWeThinkTheyAre pins the
// surfaces whose writes carry no mask at all, so every field their mapper
// doesn't assign goes out as a Go zero on every apply -- unlike the masked
// paths, nothing else would notice. setting dropped off this list once
// ips_suppression's own write (setting_ips_descriptor.go's
// ipsSuppressionKitBackend) moved from the deleted writeIpsSuppression's
// whole-object client.UpdateSetting call to the masked UpdateSettingFields
// every other unifi_setting section already used, and wan's migration
// removed the last client.Update call from any *_resource.go -- the update
// calls all live in descriptors now, which is where the pattern-liveness
// control looks when the resource files carry none. Descriptors themselves
// are out of scope here: client's and setting_usg's read-modify-write
// updates are whole-object by design, with the fetch supplying every
// unmodelled field.
func TestTheUnmaskedHandWrittenSurfacesAreTheOnesWeThinkTheyAre(t *testing.T) {
	want := []string{}
	got := unmaskedHandWrittenSurfaces(t)
	if len(got) != len(want) {
		t.Errorf("unmasked hand-written surfaces = %v, pinned as %v", got, want)
		return
	}
	for index, name := range got {
		if name != want[index] {
			t.Errorf("unmasked[%d] = %s, pinned as %s", index, name, want[index])
		}
	}
}

// unmaskedHandWrittenSurfaces derives the list from source: a surface is
// unmasked when its update is a whole-object call. A whole-object create
// isn't the same claim (a genuinely new object has nothing to overwrite), so
// only Update calls are matched -- which is what keeps wan, whose
// CreateNetwork is whole-object but UpdateNetworkFields is masked, off this list.
func unmaskedHandWrittenSurfaces(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*_resource.go")
	if err != nil {
		t.Fatalf("listing resources: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no resource files found; a comparison with an empty left side always agrees")
	}
	whole := regexp.MustCompile(`client\.Update([A-Za-z]+)\(`)
	var surfaces []string
	sawAnyCall := false
	for _, file := range files {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}
		unmasked := false
		for _, match := range whole.FindAllStringSubmatch(string(source), -1) {
			sawAnyCall = true
			if !strings.HasSuffix(match[1], "Fields") {
				unmasked = true
			}
		}
		if unmasked {
			surfaces = append(surfaces, strings.TrimSuffix(filepath.Base(file), "_resource.go"))
		}
	}
	if !sawAnyCall {
		// wan's migration removed the last client.Update call from any
		// *_resource.go -- every write now lives in a descriptor -- so the
		// pattern-liveness control reads those instead: if the regex has
		// rotted, it finds nothing there either, and an empty list would be
		// a false clean.
		descriptors, err := filepath.Glob("*_descriptor.go")
		if err != nil {
			t.Fatalf("listing descriptors: %v", err)
		}
		for _, file := range descriptors {
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("reading %s: %v", file, err)
			}
			if whole.MatchString(string(source)) {
				sawAnyCall = true
				break
			}
		}
		if !sawAnyCall {
			t.Fatal("no client Update call found in any resource or descriptor file; the " +
				"pattern is wrong and this would report an empty list as a clean estate")
		}
	}
	sort.Strings(surfaces)
	return surfaces
}
