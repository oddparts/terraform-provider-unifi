package livetest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"oddparts.dev/go-unifi/unifi"
)

// fakeLogger records every Printf call so tests can assert on what a run
// would have logged.
type fakeLogger struct {
	lines []string
}

func (f *fakeLogger) Printf(format string, v ...any) {
	f.lines = append(f.lines, fmt.Sprintf(format, v...))
}

func TestEffectiveControllerImageHonoursTheOverride(t *testing.T) {
	t.Setenv("UNIFI_TEST_CONTROLLER_IMAGE", "example.invalid/unifi:pinned")
	if got := effectiveControllerImage(); got != "example.invalid/unifi:pinned" {
		t.Errorf("with an override set, effectiveControllerImage() = %q, want the override", got)
	}
	t.Setenv("UNIFI_TEST_CONTROLLER_IMAGE", "")
	if got, want := effectiveControllerImage(), DefaultControllerImage(); got != want {
		t.Errorf("with no override, effectiveControllerImage() = %q, want %q", got, want)
	}
}

func TestDefaultControllerImageTracksTheSDK(t *testing.T) {
	got := DefaultControllerImage()
	want := regexp.MustCompile(`^ghcr\.io/oddparts/unifi-network:` + regexp.QuoteMeta(unifi.FloorVersion) + `-sim@sha256:[0-9a-f]{64}$`)
	if !want.MatchString(got) {
		t.Errorf("DefaultControllerImage() = %q, want the %s -sim tag pinned by digest", got, unifi.FloorVersion)
	}
}

func TestDefaultControllerImageRefusesAnUnpinnedFloor(t *testing.T) {
	saved := controllerImageDigests
	t.Cleanup(func() { controllerImageDigests = saved })
	controllerImageDigests = map[string]string{}
	defer func() {
		if recover() == nil {
			t.Error("DefaultControllerImage() returned an image for a floor release with no pinned digest")
		}
	}()
	DefaultControllerImage()
}

// TestVerifyControllerVersion guards the rider a sibling project's incident
// motivated: a container published under the right tag is not proof it runs
// the release that tag names. The image tags derive from the SDK's pins and
// cannot drift on their own, but nothing before this checked that the booted
// controller's own report lies within the releases the SDK serves.
func TestVerifyControllerVersion(t *testing.T) {
	for _, served := range []string{unifi.FloorVersion, unifi.UnifiVersion} {
		t.Run("served release "+served, func(t *testing.T) {
			logger := &fakeLogger{}
			if err := verifyControllerVersion(logger, testImage, served, served); err != nil {
				t.Fatalf("verifyControllerVersion() = %v, want nil for a served release", err)
			}
			if len(logger.lines) != 1 || !strings.Contains(logger.lines[0], served) {
				t.Errorf("verifyControllerVersion() logged %v, want one line naming %q", logger.lines, served)
			}
		})
	}

	for _, outside := range []string{"1.2.3", "99.0.0", "10.x.1"} {
		t.Run("release outside the SDK's span "+outside, func(t *testing.T) {
			logger := &fakeLogger{}
			err := verifyControllerVersion(logger, testImage, outside, outside)
			if err == nil {
				t.Fatal("verifyControllerVersion() = nil, want an error for a release the SDK does not serve")
			}
			for _, named := range []string{outside, unifi.FloorVersion, unifi.UnifiVersion} {
				if !strings.Contains(err.Error(), named) {
					t.Errorf("verifyControllerVersion() error = %q, want it to name %q", err, named)
				}
			}
			if strings.Contains(err.Error(), "tag") {
				t.Errorf("verifyControllerVersion() error = %q blames the image tag, which the gate never compares", err)
			}
		})
	}

	// The error says which side of the span the release falls on, so a newer
	// console is not mistaken for a mislabelled image.
	for release, want := range map[string]string{"99.0.0": "newer than", "1.2.3": "older than", "10.x.1": "not a release number"} {
		t.Run("direction for "+release, func(t *testing.T) {
			err := verifyControllerVersion(&fakeLogger{}, testImage, release, release)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("verifyControllerVersion(%q) error = %v, want it to say %q", release, err, want)
			}
		})
	}

	t.Run("empty report counts as a mismatch", func(t *testing.T) {
		logger := &fakeLogger{}
		if err := verifyControllerVersion(logger, testImage, "", ""); err == nil {
			t.Fatal("verifyControllerVersion() = nil, want an error when the controller reported no version")
		}
	})
}

const testImage = "example.test/unifi:pinned"

func TestVerifyControllerVersionChecksTheImageLabel(t *testing.T) {
	served := unifi.FloorVersion
	cases := map[string]struct {
		declared, reported string
		// wantErr lists what the error must name; nil means no error.
		wantErr []string
		wantLog string
	}{
		"declared release matches the report": {declared: served, reported: served},
		"a different declared release is a mislabelled image": {
			declared: "9.9.9", reported: served,
			wantErr: []string{testImage, "9.9.9", served, "mislabelled"},
		},
		"no declared release is logged, not refused": {
			reported: served,
			wantLog:  "declares no Network release",
		},
		"no declared release still gets the range check": {
			reported: "99.0.0",
			wantErr:  []string{"99.0.0", "newer than"},
			wantLog:  "declares no Network release",
		},
		"a matching label does not excuse a release outside the span": {
			declared: "99.0.0", reported: "99.0.0",
			wantErr: []string{"99.0.0", "newer than"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			logger := &fakeLogger{}
			err := verifyControllerVersion(logger, testImage, tc.declared, tc.reported)
			if (err != nil) != (tc.wantErr != nil) {
				t.Fatalf("verifyControllerVersion() = %v, want error %t", err, tc.wantErr != nil)
			}
			for _, named := range tc.wantErr {
				if !strings.Contains(err.Error(), named) {
					t.Errorf("verifyControllerVersion() error = %q, want it to name %q", err, named)
				}
			}
			logged := strings.Join(logger.lines, "\n")
			if tc.wantLog != "" && !strings.Contains(logged, tc.wantLog) {
				t.Errorf("verifyControllerVersion() logged %q, want %q", logged, tc.wantLog)
			}
		})
	}
}

func TestDeclaredRelease(t *testing.T) {
	cases := map[string]struct {
		labels map[string]string
		uos    bool
		want   string
	}{
		"network label, build suffix dropped": {
			labels: map[string]string{labelNetworkVersion: "11.0.104-37279-1"},
			want:   "11.0.104",
		},
		"network label wins over the image version, which is the UniFi OS release": {
			labels: map[string]string{labelNetworkVersion: "11.0.104-37279-1", labelImageVersion: "6.0.21-8"},
			want:   "11.0.104",
		},
		"image version is the fallback": {
			labels: map[string]string{labelImageVersion: "10.6.109-2"},
			want:   "10.6.109",
		},
		"an empty network label falls back": {
			labels: map[string]string{labelNetworkVersion: "", labelImageVersion: "10.6.109-5"},
			want:   "10.6.109",
		},
		"a release with no suffix is kept whole": {
			labels: map[string]string{labelNetworkVersion: "10.6.109"},
			want:   "10.6.109",
		},
		"a UniFi OS image never falls back to the console release": {
			labels: map[string]string{labelImageVersion: "6.0.21-8"},
			uos:    true,
			want:   "",
		},
		"a UniFi OS image reads its network label": {
			labels: map[string]string{labelNetworkVersion: "11.0.104-37279-1", labelImageVersion: "6.0.21-8"},
			uos:    true,
			want:   "11.0.104",
		},
		"neither label":    {labels: map[string]string{"org.unifi-containers.runtime": "{}"}, want: ""},
		"no labels at all": {labels: nil, want: ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			labels := standaloneReleaseLabels
			if tc.uos {
				labels = uosReleaseLabels
			}
			if got := declaredRelease(tc.labels, labels); got != tc.want {
				t.Errorf("declaredRelease() = %q, want %q", got, tc.want)
			}
		})
	}
	if got := declaredRelease(nil, standaloneReleaseLabels); got != "" {
		t.Errorf("declaredRelease(nil) = %q, want \"\"", got)
	}
}

func TestReleaseInRangeComparesNumerically(t *testing.T) {
	for _, testCase := range []struct {
		release string
		want    bool
	}{
		{"10.6.109", true},
		{"10.10.0", true}, // 10 > 6 numerically, though "1" < "6" as text
		{"11.0.104", true},
		{"10.6.108", false},
		{"11.0.105", false},
		{"9.99.999", false},
	} {
		if got := releaseInRange(testCase.release, "10.6.109", "11.0.104"); got != testCase.want {
			t.Errorf("releaseInRange(%q) = %t, want %t", testCase.release, got, testCase.want)
		}
	}
}

func TestStopToleratesTheNilControllerAFailedStartReturns(t *testing.T) {
	var c *Controller
	if err := c.Stop(&fakeLogger{}); err != nil {
		t.Errorf("Stop on a nil controller = %v, want nil so the start error is the one reported", err)
	}
}

func TestDefaultWANCarriesALoadBalanceTypeOnlyWhereRequired(t *testing.T) {
	for version, want := range map[string]string{"10.6.109": "", "11.1.61": "failover-only"} {
		got := ""
		if wan := defaultWAN(version); wan.WANLoadBalanceType != nil {
			got = *wan.WANLoadBalanceType
		}
		if got != want {
			t.Errorf("defaultWAN(%q) load balance type %q, want %q", version, got, want)
		}
	}
}

// TestHarnessClientMigratesAStandaloneController drives the client Start
// migrates with against a standalone controller behind a self-signed
// certificate: the migration must ride that client's session and path style,
// with no second login.
func TestHarnessClientMigratesAStandaloneController(t *testing.T) {
	var logins, migrates int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			http.Redirect(w, r, "/manage", http.StatusFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/login":
			logins++
			http.SetCookie(w, &http.Cookie{Name: "unifises", Value: "session", Path: "/"})
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[]}`))
		case r.URL.Path == "/status":
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok","server_version":"10.6.109"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v2/api/site/default/firewall/migrate":
			if _, err := r.Cookie("unifises"); err != nil {
				t.Errorf("migrate carried no session cookie")
			}
			migrates++
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/api/site/default/firewall/zone":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"_id":"z1","name":"Internal","zone_key":"internal"}]`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	client, err := newAPIClient(context.Background(), apiCredentials{
		endpoint: server.URL, user: "admin", password: "admin",
	})
	if err != nil {
		t.Fatalf("newAPIClient: %v", err)
	}
	if _, err := client.MigrateZoneBasedFirewall(context.Background(), "default"); err != nil {
		t.Fatalf("MigrateZoneBasedFirewall: %v", err)
	}
	if migrates != 1 || logins != 1 {
		t.Errorf("migrates = %d, logins = %d, want one each", migrates, logins)
	}
}
