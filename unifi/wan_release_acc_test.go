package unifi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// wanApplyRecorder wraps the provider server to see what plugin-testing
// can't show: the warnings an apply returns, and the private state it hands
// core. With dropPrivate set it also discards that private state, which is
// exactly the state a provider from before the adoption flag wrote.
type wanApplyRecorder struct {
	dropPrivate bool

	mu       sync.Mutex
	warnings []*tfprotov6.Diagnostic
	dropped  [][]byte
}

func (r *wanApplyRecorder) factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"unifi": func() (tfprotov6.ProviderServer, error) {
			server, err := providerFactories["unifi"]()
			if err != nil {
				return nil, err
			}
			return &wanRecordingServer{ProviderServer: server, recorder: r}, nil
		},
	}
}

func (r *wanApplyRecorder) releaseWarning(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.warnings {
		if d.Summary == "WAN Released, Not Deleted" && strings.Contains(d.Detail, id) {
			return nil
		}
	}
	return fmt.Errorf("no \"WAN Released, Not Deleted\" warning naming %s; warnings seen: %v", id, r.warnings)
}

func (r *wanApplyRecorder) noWarnings() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.warnings) != 0 {
		return fmt.Errorf("unexpected warnings: %v", r.warnings)
	}
	return nil
}

type wanRecordingServer struct {
	tfprotov6.ProviderServer
	recorder *wanApplyRecorder
}

func (s *wanRecordingServer) ApplyResourceChange(
	ctx context.Context, req *tfprotov6.ApplyResourceChangeRequest,
) (*tfprotov6.ApplyResourceChangeResponse, error) {
	resp, err := s.ProviderServer.ApplyResourceChange(ctx, req)
	if resp == nil || req.TypeName != "unifi_wan" {
		return resp, err
	}
	s.recorder.mu.Lock()
	defer s.recorder.mu.Unlock()
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityWarning {
			s.recorder.warnings = append(s.recorder.warnings, d)
		}
	}
	if s.recorder.dropPrivate && len(resp.Private) > 0 {
		s.recorder.dropped = append(s.recorder.dropped, resp.Private)
		resp.Private = nil
	}
	return resp, err
}

// testAccWANInGroup returns the id of the site's WAN in group, or "".
func testAccWANInGroup(t *testing.T, group string) string {
	t.Helper()
	return wanInGroup(testAccListNetworks(t), group)
}

func testAccListNetworks(t *testing.T) []unifi.Network {
	t.Helper()
	networks, err := testAccRawDeviceClient(t).ListNetwork(context.Background(), testAccDeviceSite())
	if err != nil {
		t.Fatalf("listing networks: %v", err)
	}
	return networks
}

func wanInGroup(networks []unifi.Network, group string) string {
	for _, n := range networks {
		if util.OrZero(n.Purpose) == unifi.PurposeWAN && n.WANNetworkGroup != nil && *n.WANNetworkGroup == group {
			return n.ID
		}
	}
	return ""
}

// secondaryWANGroups are the groups past the primary that the networkconf
// definitions allow (wan_networkgroup matches WAN[2-9]?), in fill order.
var secondaryWANGroups = []string{"WAN2", "WAN3", "WAN4", "WAN5", "WAN6", "WAN7", "WAN8", "WAN9"}

// freeWANGroup returns the first secondary group with no WAN in it, or "". A
// site with a dual-WAN gateway already holds WAN2.
func freeWANGroup(networks []unifi.Network) string {
	for _, group := range secondaryWANGroups {
		if wanInGroup(networks, group) == "" {
			return group
		}
	}
	return ""
}

// testAccFreeWANGroup is freeWANGroup against the site under test. It runs
// before resource.Test because the step's config names the group, so it
// returns "" without TF_ACC, where resource.Test skips anyway.
func testAccFreeWANGroup(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		return ""
	}
	preCheck(t)
	group := freeWANGroup(testAccListNetworks(t))
	if group == "" {
		t.Fatalf("every secondary WAN group %v already has a WAN; this test needs one free",
			secondaryWANGroups)
	}
	return group
}

// freeFailoverPriority returns the first priority that no WAN has, or 0. The
// controller refuses one that is taken.
func freeFailoverPriority(networks []unifi.Network) int64 {
	for priority := int64(1); priority <= 9; priority++ {
		if !slices.ContainsFunc(networks, func(n unifi.Network) bool {
			return util.OrZero(n.Purpose) == unifi.PurposeWAN && util.OrZero(n.WANFailoverPriority) == priority
		}) {
			return priority
		}
	}
	return 0
}

func testAccCaptureID(name string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s not in state", name)
		}
		*id = rs.Primary.ID
		return nil
	}
}

func testAccWANStillExists(t *testing.T, id string) error {
	if _, err := testAccRawDeviceClient(t).GetNetwork(context.Background(), testAccDeviceSite(), id); err != nil {
		return fmt.Errorf("WAN %s is gone from the controller after destroy: %w", id, err)
	}
	return nil
}

func testAccWANConfig(name, group string) string {
	groupLine := ""
	if group != "" {
		groupLine = fmt.Sprintf("networkgroup = %q", group)
	}
	return fmt.Sprintf(`
resource "unifi_wan" "test" {
  name    = %q
  type    = "dhcp"
  enabled = true
  %s
}
`, name, groupLine)
}

// A unifi_wan in the "WAN" group adopts the WAN the site already has; its
// destroy must leave that WAN on the controller and say so. The 10.6.101 test
// controller allows deleting it, so before the adoption flag this test saw
// the site's primary WAN deleted.
func TestAccWANFramework_destroyReleasesAdoptedWAN(t *testing.T) {
	recorder := &wanApplyRecorder{}
	var seeded, id string
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			preCheck(t)
			if seeded = testAccWANInGroup(t, "WAN"); seeded == "" {
				t.Fatal("the site has no WAN in group WAN to adopt")
			}
		},
		ProtoV6ProviderFactories: recorder.factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := testAccWANStillExists(t, id); err != nil {
				return err
			}
			return recorder.releaseWarning(id)
		},
		Steps: []resource.TestStep{{
			Config: testAccWANConfig(acctest.RandomWithPrefix("tf-acc-wan-adopted"), ""),
			Check: resource.ComposeTestCheckFunc(
				testAccCaptureID("unifi_wan.test", &id),
				func(*terraform.State) error {
					if id != seeded {
						return fmt.Errorf("unifi_wan id = %s, want the adopted WAN %s", id, seeded)
					}
					return nil
				},
			),
		}},
	})
}

// A unifi_wan in a group with no WAN yet creates one, and its destroy deletes
// it as before.
func TestAccWANFramework_destroyDeletesCreatedWAN(t *testing.T) {
	recorder := &wanApplyRecorder{}
	var id string
	group := testAccFreeWANGroup(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: recorder.factories(),
		CheckDestroy: func(*terraform.State) error {
			_, err := testAccRawDeviceClient(t).GetNetwork(context.Background(), testAccDeviceSite(), id)
			var notFound *unifi.NotFoundError
			if !errors.As(err, &notFound) {
				return fmt.Errorf("created WAN %s should be deleted, read answered %v", id, err)
			}
			return recorder.noWarnings()
		},
		Steps: []resource.TestStep{{
			Config: testAccWANConfig(acctest.RandomWithPrefix("tf-acc-wan-created"), group),
			Check:  testAccCaptureID("unifi_wan.test", &id),
		}},
	})
}

// State from a provider that predates the adoption flag carries no private
// state. The recorder strips it from the create, so this WAN, which the
// provider did create, must still be released: nothing proves otherwise.
func TestAccWANFramework_destroyReleasesWANWithoutTheFlag(t *testing.T) {
	recorder := &wanApplyRecorder{dropPrivate: true}
	var id string
	group := testAccFreeWANGroup(t)
	t.Cleanup(func() {
		if id == "" {
			return
		}
		client := testAccRawDeviceClient(t)
		ctx := context.Background()
		n, err := client.GetNetwork(ctx, testAccDeviceSite(), id)
		if err != nil {
			return
		}
		if err := client.DeleteNetwork(ctx, testAccDeviceSite(), id, *n.Name); err != nil {
			t.Errorf("removing the released %s WAN %s: %v", group, id, err)
		}
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: recorder.factories(),
		CheckDestroy: func(*terraform.State) error {
			recorder.mu.Lock()
			dropped := len(recorder.dropped)
			recorder.mu.Unlock()
			if dropped == 0 {
				return errors.New("the create returned no private state to strip, so this " +
					"test never exercised state without the flag")
			}
			if err := testAccWANStillExists(t, id); err != nil {
				return err
			}
			return recorder.releaseWarning(id)
		},
		Steps: []resource.TestStep{{
			Config: testAccWANConfig(acctest.RandomWithPrefix("tf-acc-wan-noflag"), group),
			Check:  testAccCaptureID("unifi_wan.test", &id),
		}},
	})
}

// The migrated Network 11 fixtures hold a WAN2 for their gateway, so the
// create-and-delete tests pick a group by what the site holds.
func TestFreeFailoverPriority(t *testing.T) {
	first, second := int64(1), int64(2)
	wans := []unifi.Network{
		{Purpose: new(unifi.PurposeWAN), WANFailoverPriority: &first},
		{Purpose: new(unifi.PurposeWAN)},
		{Purpose: new(unifi.PurposeWAN), WANFailoverPriority: &second},
	}
	for held, want := range []int64{1, 2, 2, 3} {
		if got := freeFailoverPriority(wans[:held]); got != want {
			t.Errorf("with %d WANs: %d, want %d", held, got, want)
		}
	}
}

func TestFreeWANGroup(t *testing.T) {
	wan := func(id, group string) unifi.Network {
		return unifi.Network{ID: id, Purpose: new(unifi.PurposeWAN), WANNetworkGroup: &group}
	}
	notAWAN := "WAN3"
	for _, tc := range []struct {
		name     string
		networks []unifi.Network
		want     string
	}{
		{"fresh site", []unifi.Network{wan("a", "WAN")}, "WAN2"},
		{"site already holding WAN2", []unifi.Network{wan("a", "WAN"), wan("b", "WAN2")}, "WAN3"},
		{"a gap is filled first", []unifi.Network{wan("a", "WAN"), wan("c", "WAN3")}, "WAN2"},
		{
			"only a WAN holds a group",
			[]unifi.Network{
				wan("a", "WAN"), wan("b", "WAN2"),
				{ID: "c", Purpose: new(unifi.PurposeCorporate), WANNetworkGroup: &notAWAN},
			},
			"WAN3",
		},
		{
			"every group held",
			[]unifi.Network{
				wan("a", "WAN2"), wan("b", "WAN3"), wan("c", "WAN4"), wan("d", "WAN5"),
				wan("e", "WAN6"), wan("f", "WAN7"), wan("g", "WAN8"), wan("h", "WAN9"),
			},
			"",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := freeWANGroup(tc.networks); got != tc.want {
				t.Errorf("freeWANGroup = %q, want %q", got, tc.want)
			}
		})
	}
}
