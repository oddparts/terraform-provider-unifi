// Package livetest adds to testkit what the provider's acceptance tests need:
// the images, a ready API client, emulated devices and a leak check.
//
// It is internal and test-only: nothing the provider ships imports it.
package livetest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/unifi-containers/testkit"
)

// Logger is the sliver of the provider's logger this fixture needs. Taking an
// interface keeps the dependency pointing one way: the provider's test files
// import this package, so this package must not import the provider.
type Logger interface {
	Printf(format string, v ...any)
}

// Controller is a running controller and the fleet informing it.
type Controller struct {
	// Endpoint is the controller API URL reachable from this process.
	Endpoint string
	// Client is a logged-in API client.
	Client *unifi.ApiClient

	booted *testkit.Controller
	fleet  *deviceFleet
}

// The OCI labels an image declares its Network release in. UniFi OS images,
// and unifi-network images from 10.6.109-5, carry the first; older
// unifi-network images only the second.
const (
	labelNetworkVersion = "org.unifi-containers.network-version"
	labelImageVersion   = "org.opencontainers.image.version"
)

// On a UniFi OS image the OCI version is the console release (6.0.21-8), not
// Network's, so only a standalone unifi-network image may fall back to it.
var (
	standaloneReleaseLabels = []string{labelNetworkVersion, labelImageVersion}
	uosReleaseLabels        = []string{labelNetworkVersion}
)

// declaredRelease is the Network release the first set label in labels
// declares, without its build suffix ("10.6.109-5" declares 10.6.109), or ""
// when none is set.
func declaredRelease(imageLabels map[string]string, labels []string) string {
	for _, label := range labels {
		if value := imageLabels[label]; value != "" {
			return releasePart(value)
		}
	}
	return ""
}

func releasePart(version string) string {
	release, _, _ := strings.Cut(version, "-")
	return release
}

// verifyControllerVersion fails the run when the booted image is not the
// release it declares, or when the version the controller itself reports
// falls outside the releases the SDK serves, [unifi.FloorVersion,
// unifi.UnifiVersion].
//
// An image that declares no release is allowed: a caller may override the
// image with one this project did not build.
func verifyControllerVersion(logger Logger, image, declared, reported string) error {
	logger.Printf("UniFi controller version: %s", reported)
	switch {
	case declared == "":
		logger.Printf("image %s declares no Network release label", image)
	case declared != releasePart(reported):
		return fmt.Errorf("image %s declares Network release %s, but the controller it booted "+
			"reports %q: the image is mislabelled", image, declared, reported)
	}
	if releaseInRange(reported, unifi.FloorVersion, unifi.UnifiVersion) {
		return nil
	}
	// The range gate compares the report with the SDK's span, so it says
	// which side of the span the release falls on and no more.
	served := fmt.Sprintf("the releases this SDK serves (%s to %s)", unifi.FloorVersion, unifi.UnifiVersion)
	parsed, ok := parseRelease(reported)
	low, _ := parseRelease(unifi.FloorVersion)
	switch {
	case !ok:
		return fmt.Errorf("controller reported version %q, which is not a release number; "+
			"cannot check it against %s", reported, served)
	case slices.Compare(parsed, low) < 0:
		return fmt.Errorf("controller reported version %q, older than %s: "+
			"pin a controller image at or above %s", reported, served, unifi.FloorVersion)
	default:
		return fmt.Errorf("controller reported version %q, newer than %s: "+
			"move go-unifi to a release that serves it, or pin an older controller image",
			reported, served)
	}
}

// releaseInRange reports whether a dotted numeric release lies between floor
// and ceiling inclusive. An unreadable release is out of range.
func releaseInRange(release, floor, ceiling string) bool {
	parsed, ok := parseRelease(release)
	if !ok {
		return false
	}
	low, lowOK := parseRelease(floor)
	high, highOK := parseRelease(ceiling)
	return lowOK && highOK && slices.Compare(low, parsed) <= 0 && slices.Compare(parsed, high) <= 0
}

func parseRelease(release string) ([]int, bool) {
	if release == "" {
		return nil, false
	}
	parts := strings.Split(release, ".")
	numbers := make([]int, len(parts))
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return nil, false
		}
		numbers[i] = number
	}
	return numbers, true
}

// Start brings up the controller, waits for its API, then starts the device
// fleet and publishes each device's MAC to the variable its tests read.
//
// The caller must call Stop, whatever happens: the herder has to be signalled
// and drained before the controller's network goes.
func Start(ctx context.Context, logger Logger) (*Controller, error) {
	c := &Controller{}

	// Named before the start, so a failed start still records what it tried.
	image := effectiveControllerImage()
	logger.Printf("UniFi controller image: %s", image)
	booted, err := testkit.Run(ctx, standaloneOptions(logger, image))
	if err != nil {
		return c, err
	}
	c.booted = booted
	logSessionEvidence(ctx, logger, booted.Container)

	c.Endpoint = booted.BaseURL
	logger.Printf("UniFi controller endpoint: %s", c.Endpoint)
	credentials := apiCredentials{endpoint: c.Endpoint, user: booted.Username, password: booted.Password}
	if err := exportProviderEnv(credentials); err != nil {
		return c, err
	}

	client, err := waitForAPI(ctx, logger, credentials)
	if err != nil {
		return c, err
	}
	c.Client = client
	declared := declaredRelease(booted.Labels, standaloneReleaseLabels)
	if err := verifyControllerVersion(logger, image, declared, client.Version()); err != nil {
		return c, err
	}
	if err := exportControllerVersion(client.Version()); err != nil {
		return c, err
	}

	// Every device the suite drives comes from the herder, which owns device
	// planning and device-container lifecycle only: the network, the
	// controller, adoption and the assertions stay this fixture's job.
	fleet, err := StartDevices(ctx, logger, booted.Network, booted.InformURL)
	if err != nil {
		return c, err
	}
	c.fleet = fleet

	for _, member := range herderFleet {
		device := fleet.devices[member.Env]
		if err := readyHerderDevice(ctx, logger, client, member, device.MAC); err != nil {
			return c, err
		}
		if err := os.Setenv(member.Env, device.MAC); err != nil {
			return c, fmt.Errorf("publish %s: %w", member.Env, err)
		}
	}
	zones, err := client.MigrateZoneBasedFirewall(ctx, "default")
	if err != nil {
		return c, err
	}
	logger.Printf("✓ zone-based firewall on, %d zones", len(zones))
	return c, nil
}

// Stop tears the fixture down in the only order that works: the herder first,
// then the controller and its network. A herder that failed, even after the
// tests ran, fails Stop: a fleet that went away mid-run means some tests ran
// without devices.
func (c *Controller) Stop(logger Logger) error {
	if c == nil {
		return nil
	}
	var herderErr error
	if c.fleet != nil {
		if err := c.fleet.stop(logger); err != nil {
			herderErr = fmt.Errorf("stop the herder: %w", err)
		}
	}
	if c.booted == nil {
		return herderErr
	}
	logger.Printf("RUNNING TEAR DOWN")
	// Not the caller's context: teardown has to run even when the context
	// that started everything is already cancelled.
	return errors.Join(herderErr, c.booted.Terminate(context.Background()))
}

// exportProviderEnv points the provider under test at this controller.
func exportProviderEnv(credentials apiCredentials) error {
	for name, value := range map[string]string{
		"UNIFI_USERNAME": credentials.user,
		"UNIFI_PASSWORD": credentials.password,
		"UNIFI_INSECURE": "true",
		"UNIFI_API":      credentials.endpoint,
		"UNIFI_API_KEY":  credentials.apiKey,
	} {
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
	}
	return nil
}

// ControllerVersionEnv carries the version the running controller reported,
// once verifyControllerVersion has accepted it, so a test can ask what the
// release under it serves without logging in.
const ControllerVersionEnv = "UNIFI_TEST_CONTROLLER_VERSION"

func exportControllerVersion(version string) error {
	if err := os.Setenv(ControllerVersionEnv, version); err != nil {
		return fmt.Errorf("set %s: %w", ControllerVersionEnv, err)
	}
	return nil
}

// apiCredentials is how the harness and the provider under test reach a
// controller: a standalone controller takes a login, a UniFi OS console its
// minted API key.
type apiCredentials struct {
	endpoint, user, password, apiKey string
}

// newAPIClient logs in the client the harness drives everything through.
// Controller images serve self-signed certificates, hence AllowInsecure.
func newAPIClient(ctx context.Context, credentials apiCredentials) (*unifi.ApiClient, error) {
	return unifi.New(ctx, &unifi.Config{
		BaseURL:        credentials.endpoint,
		Username:       credentials.user,
		Password:       credentials.password,
		APIKey:         credentials.apiKey,
		AllowInsecure:  true,
		TimeoutSeconds: util.Ptr(30),
		CloudConnector: false,
	})
}

// waitForAPI waits for the controller API to be ready and accepting JSON
// requests. This is the fixture's readiness gate: it proves the API the tests
// drive is initialized, which the container healthcheck alone never did.
func waitForAPI(
	ctx context.Context,
	logger Logger,
	credentials apiCredentials,
) (client *unifi.ApiClient, err error) {
	// Generous on purpose: this is now the only readiness gate, and a cold
	// controller on a busy runner has been seen spending minutes in JVM
	// startup before it serves anything.
	maxRetries := 120
	retryDelay := 3 * time.Second

	logger.Printf(
		"Waiting for UniFi API to be ready (max %d attempts, %v between attempts)...",
		maxRetries,
		retryDelay,
	)

	var loginSuccessful bool
	for i := range maxRetries {
		// Step 1: log in.
		client, err = newAPIClient(ctx, credentials)
		if err != nil {
			var limited *unifi.RateLimitError
			if errors.As(err, &limited) {
				// Retrying a rate-limited login only extends the lockout; the
				// healthcheck already proved login works, so report it.
				return nil, fmt.Errorf("controller rate-limited the harness login (retry after %v): %w", limited.RetryAfter, err)
			}
			if i < maxRetries-1 {
				if (i+1)%10 == 0 {
					logger.Printf(
						"Still waiting for login... (attempt %d/%d): %v", i+1, maxRetries, err,
					)
				}
				time.Sleep(retryDelay)
				continue
			}
			return nil, fmt.Errorf(
				"UniFi API login did not succeed after %d attempts (waited %v): %w",
				maxRetries, time.Duration(maxRetries)*retryDelay, err,
			)
		}

		if !loginSuccessful {
			logger.Printf("✓ Login successful after %d attempts", i+1)
			loginSuccessful = true
		}

		// Step 2: sites are initialized.
		sites, err := client.ListSites(ctx)
		if err != nil || len(sites) == 0 {
			if i < maxRetries-1 {
				if (i+1)%10 == 0 {
					logger.Printf(
						"Sites not ready yet... (attempt %d/%d): %v", i+1, maxRetries, err,
					)
				}
				time.Sleep(retryDelay)
				continue
			}
			if err != nil {
				return nil, fmt.Errorf(
					"UniFi API sites not ready after %d attempts: %w", maxRetries, err,
				)
			}
			return nil, fmt.Errorf("no sites available after %d attempts", maxRetries)
		}

		// Step 3: the devices endpoint answers. An empty list is the expected
		// answer here: the controller starts with no devices of its own, and
		// the herder has not run yet.
		if _, err := client.ListDevice(ctx, "default"); err != nil {
			if i < maxRetries-1 {
				if (i+1)%10 == 0 {
					logger.Printf(
						"Devices endpoint not ready... (attempt %d/%d): %v", i+1, maxRetries, err,
					)
				}
				time.Sleep(retryDelay)
				continue
			}
			return nil, fmt.Errorf(
				"device endpoint not operational after %d attempts: %w", maxRetries, err,
			)
		}

		// Step 4: networks are initialized.
		networks, err := client.ListNetwork(ctx, "default")
		if err != nil || len(networks) == 0 {
			if i < maxRetries-1 {
				if (i+1)%10 == 0 {
					logger.Printf(
						"Networks not ready yet... (attempt %d/%d): %v", i+1, maxRetries, err,
					)
				}
				time.Sleep(retryDelay)
				continue
			}
			if err != nil {
				return nil, fmt.Errorf(
					"UniFi API networks not ready after %d attempts: %w", maxRetries, err,
				)
			}
			return nil, fmt.Errorf("no networks available after %d attempts", maxRetries)
		}

		ensureWAN(ctx, logger, client, networks)

		logger.Printf(
			"✓ UniFi API fully ready (login + %d sites + devices endpoint) after %d attempts",
			len(sites), i+1,
		)
		return client, nil
	}

	return nil, fmt.Errorf("UniFi API did not become ready after %d attempts", maxRetries)
}

// ensureWAN creates the default WAN network when the controller has none.
// Resources under test reference it, and a fresh controller does not always
// bring one of its own.
//
// A failure here is deliberately not fatal, which is why nothing is returned:
// only some tests need a WAN, and the ones that do report its absence far more
// precisely than a setup error could.
func ensureWAN(
	ctx context.Context,
	logger Logger,
	client *unifi.ApiClient,
	networks []unifi.Network,
) {
	for _, n := range networks {
		if util.OrZero(n.Purpose) == unifi.PurposeWAN && n.WANNetworkGroup != nil &&
			*n.WANNetworkGroup == "WAN" {
			return
		}
	}
	logger.Printf("No default WAN network found, creating \"Internet 1\"...")
	if _, err := client.CreateNetwork(ctx, "default", defaultWAN(client.Version())); err != nil {
		logger.Printf("Failed to create default WAN network: %v", err)
		return
	}
	logger.Printf("✓ Created default WAN network \"Internet 1\"")
}

// defaultWAN is the WAN ensureWAN creates. A release that refuses a WAN
// create without wan_load_balance_type, as Network 11 does with no default
// of its own, gets failover-only, the same choice unifi_wan makes.
func defaultWAN(version string) *unifi.Network {
	wan := &unifi.Network{
		Name:            util.Ptr("Internet 1"),
		Purpose:         new(unifi.PurposeWAN),
		WANNetworkGroup: util.Ptr("WAN"),
		WANType:         util.Ptr("dhcp"),
	}
	required := unifi.BehaviorFor(version).RequiredOnCreateWhen["Network"]["purpose=wan"]
	if slices.Contains(required, "wan_load_balance_type") {
		wan.WANLoadBalanceType = util.Ptr("failover-only")
	}
	return wan
}
