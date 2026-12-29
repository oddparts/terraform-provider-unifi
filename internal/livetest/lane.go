package livetest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// The acceptance suite runs in one of two lanes, one per release the SDK
// serves. The standalone lane runs the oldest release as a standalone
// Network -sim controller with the emulated device fleet. Network 11 has no
// standalone build, so the UniFi OS lane runs the newest release on a
// UniFi OS console, in the state one of its fixture images carries. The
// seeded console gets the emulated fleet too.
const (
	envLane        = "UNIFI_TEST_LANE"
	LaneStandalone = "standalone"
	LaneUOS        = "uos"
)

// DefaultUOSConsoleImage is UniFi OS Server 6.0.24 with its setup completed
// and an owner seeded, running Network 11.1.61. Pinned by digest: the tag
// slides. Every UniFi OS image this package names is the same release
// (unifi-containers uos-network11/6.0.24-2), so the lanes differ only in
// their state.
const DefaultUOSConsoleImage = "ghcr.io/oddparts/unifi-os-server:11.1.61-uos6.0.24-seeded" +
	"@sha256:56199c44b76d9f2139602271b013cfd17fdb5cc1b7698e3632a53dc942f0fa50"

// UOSMigratedImage is the seeded console with a fixture site written on
// Network 10.6.109, on the legacy firewall, and already upgraded to 11.1.61.
// Its site holds an adopted access point, switch and gateway, re-keyed by the
// upgrade and offline until something informs as them again.
const UOSMigratedImage = "ghcr.io/oddparts/unifi-os-server:11.1.61-uos6.0.24-migrated" +
	"@sha256:e7d63d3f90e7a3354ea29c8740afe5c999e3e28be532e8ce6c9b20e2841f4e1c"

// UOSMigratedZBFImage is UOSMigratedImage with the site switched to the
// zone-based firewall on 10.6.109, before the upgrade.
const UOSMigratedZBFImage = "ghcr.io/oddparts/unifi-os-server:11.1.61-uos6.0.24-migrated-zbf" +
	"@sha256:3a5bd97a41d3bf0d8d7db5360e48045e67ed09766043cada7da09ffb74a4abc7"

// UNIFI_TEST_UOS_FIXTURE picks the state the UniFi OS lane starts from. The
// seeded console starts as an empty site and is given the emulated fleet. The
// migrated ones carry devices of their own, which nothing informs as.
const (
	envUOSFixture         = "UNIFI_TEST_UOS_FIXTURE"
	UOSFixtureSeeded      = "seeded"
	UOSFixtureMigrated    = "migrated"
	UOSFixtureMigratedZBF = "migrated-zbf"
)

type uosFixture struct {
	image string
	// devices says the site carries the migrated fleet, whose MACs the lane
	// publishes the way the standalone lane publishes the herder's.
	devices bool
}

var uosFixtures = map[string]uosFixture{
	UOSFixtureSeeded:      {image: DefaultUOSConsoleImage},
	UOSFixtureMigrated:    {image: UOSMigratedImage, devices: true},
	UOSFixtureMigratedZBF: {image: UOSMigratedZBFImage, devices: true},
}

// uosFixtureDevices maps the migrated fleet onto the variables the device
// tests read. Devices are found by type rather than MAC: the MACs belong to
// the image build, not to this repository.
var uosFixtureDevices = []struct {
	Type string
	Env  string
}{
	{Type: "usw", Env: EnvAccDeviceMAC},
	{Type: "uap", Env: EnvAccAPMAC},
}

// LaneFromEnv reads UNIFI_TEST_LANE. Unset means the standalone lane.
func LaneFromEnv() (string, error) {
	switch lane := strings.ToLower(os.Getenv(envLane)); lane {
	case "", LaneStandalone:
		return LaneStandalone, nil
	case LaneUOS:
		return LaneUOS, nil
	default:
		return "", fmt.Errorf("%s=%q names no lane; use %q or %q", envLane, lane, LaneStandalone, LaneUOS)
	}
}

// uosFixtureFromEnv reads UNIFI_TEST_UOS_FIXTURE. Unset means the seeded
// console. UNIFI_TEST_UOS_IMAGE, when set, replaces the fixture's image but
// not what the lane expects to find on it.
func uosFixtureFromEnv() (uosFixture, error) {
	name := strings.ToLower(os.Getenv(envUOSFixture))
	if name == "" {
		name = UOSFixtureSeeded
	}
	fixture, ok := uosFixtures[name]
	if !ok {
		return uosFixture{}, fmt.Errorf("%s=%q names no fixture; use %q, %q or %q",
			envUOSFixture, name, UOSFixtureSeeded, UOSFixtureMigrated, UOSFixtureMigratedZBF)
	}
	if image := os.Getenv("UNIFI_TEST_UOS_IMAGE"); image != "" {
		fixture.image = image
	}
	return fixture, nil
}

// publishFixtureDevices exports the MAC of each device the tests drive. Each
// type must appear exactly once: with two candidates the controller's list
// order would pick the device under test.
func publishFixtureDevices(ctx context.Context, logger Logger, client *unifi.ApiClient) error {
	devices, err := client.ListDevice(ctx, "default")
	if err != nil {
		return fmt.Errorf("list the fixture's devices: %w", err)
	}
	for _, want := range uosFixtureDevices {
		var found []unifi.Device
		var macs []string
		for _, device := range devices {
			if util.OrZero(device.Type) == want.Type {
				found = append(found, device)
				macs = append(macs, util.OrZero(device.MAC))
			}
		}
		if len(found) != 1 {
			return fmt.Errorf("the fixture site has %d devices of type %q %v, want exactly one",
				len(found), want.Type, macs)
		}
		logger.Printf("fixture device %s: %s (adopted %t, state %d)",
			want.Type, util.OrZero(found[0].MAC), util.OrZero(found[0].Adopted), util.OrZero(found[0].State))
		if err := os.Setenv(want.Env, util.OrZero(found[0].MAC)); err != nil {
			return fmt.Errorf("publish %s: %w", want.Env, err)
		}
	}
	return nil
}

// UOSLane is the UniFi OS lane's running console.
type UOSLane struct {
	console *UOSConsole
	fleet   *deviceFleet
}

// StartUOSLane boots the fixture's console, waits for its Network API to
// answer through the minted API key, checks the release it runs, publishes
// the fixture's devices, and points the provider under test at it. Like
// Start, it returns a usable handle even when it fails partway, and the
// caller must call Stop.
func StartUOSLane(ctx context.Context, logger Logger) (*UOSLane, error) {
	fixture, err := uosFixtureFromEnv()
	if err != nil {
		return &UOSLane{}, err
	}
	name := cmp.Or(strings.ToLower(os.Getenv(envUOSFixture)), UOSFixtureSeeded)
	logger.Printf("UniFi OS console fixture %s: %s", name, fixture.image)
	console, err := StartUOSConsole(ctx, logger.Printf, fixture.image)
	lane := &UOSLane{console: console}
	if err != nil {
		return lane, err
	}
	logSessionEvidence(ctx, logger, console.booted.Container)
	logger.Printf("UniFi OS console endpoint: %s", console.APIURL)
	credentials := apiCredentials{
		endpoint: console.APIURL,
		user:     console.booted.Username,
		password: console.booted.Password,
		apiKey:   console.APIKey,
	}
	client, err := waitForAPI(ctx, logger, credentials)
	if err != nil {
		return lane, err
	}
	declared := declaredRelease(console.booted.Labels, uosReleaseLabels)
	if err := verifyControllerVersion(logger, fixture.image, declared, client.Version()); err != nil {
		return lane, err
	}
	if err := exportControllerVersion(client.Version()); err != nil {
		return lane, err
	}
	if fixture.devices {
		if err := publishFixtureDevices(ctx, logger, client); err != nil {
			return lane, err
		}
	} else if lane.fleet, err = startFleet(ctx, logger, client, console.booted); err != nil {
		return lane, err
	}
	return lane, exportProviderEnv(credentials)
}

// Stop ends the fleet, then removes the console and its volumes.
func (l *UOSLane) Stop(logger Logger) error {
	if l == nil {
		return nil
	}
	var herderErr error
	if l.fleet != nil {
		if err := l.fleet.stop(logger); err != nil {
			herderErr = fmt.Errorf("stop the herder: %w", err)
		}
	}
	if l.console == nil {
		return herderErr
	}
	logger.Printf("RUNNING TEAR DOWN")
	return errors.Join(herderErr, l.console.Stop(context.Background()))
}
