// Package controllertest brings up the UniFi controller the acceptance tests
// run against, and the fake devices they drive.
//
// It is internal and test-only: nothing the provider ships imports it. It
// lives in its own package rather than in the provider's test files so the
// fixture can be unit-tested on its own terms, and so it keeps the shape of
// go-unifi's controllertest — both repositories drive the same herder process
// against the same controller images, and the two fixtures should not drift.
package controllertest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/docker/compose/v2/pkg/api"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/compose"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// Logger is the sliver of the provider's logger this fixture needs. Taking an
// interface keeps the dependency pointing one way: the provider's test files
// import this package, so this package must not import the provider.
type Logger interface {
	Printf(format string, v ...any)
}

// Credentials the controller image seeds itself with.
const (
	controllerUser     = "admin"
	controllerPassword = "admin"

	// envRemoveControllerImages restores the old teardown behaviour for an
	// operator that deliberately wants it. Ordinary acceptance runs preserve
	// their digest-pinned controller image so a released/candidate pair can run
	// without contacting a registry between attempts.
	envRemoveControllerImages = "UNIFI_TEST_REMOVE_CONTROLLER_IMAGES"

	// controllerLogTailLines bounds the startup-failure dump: enough to show
	// why the controller stalled, not so much that it floods the run log.
	controllerLogTailLines = 60
)

// Controller is a running controller and the fleet informing it.
type Controller struct {
	// Endpoint is the controller API URL reachable from this process.
	Endpoint string
	// Client is a logged-in API client.
	Client *unifi.ApiClient

	stack compose.ComposeStack
	fleet *deviceFleet
}

// DefaultControllerImage is the emulated controller the standalone lane runs
// against when UNIFI_TEST_CONTROLLER_IMAGE is unset: the -sim build of the
// oldest release the SDK serves. Network 11 has no standalone build, so the
// newest release runs on a UniFi OS console instead (see StartUOSLane).
// Bumping the SDK moves the image with it; nothing else in this repository
// names the version.
func DefaultControllerImage() string {
	digest, ok := controllerImageDigests[unifi.FloorVersion]
	if !ok {
		panic("controllertest: no pinned controller image digest for floor release " + unifi.FloorVersion)
	}
	return "ghcr.io/oddparts/unifi-network:" + unifi.FloorVersion + "-sim@" + digest
}

// controllerImageDigests pins the -sim tag of each floor release by digest.
// The tag slides, and with a pull-if-missing policy each runner otherwise
// tests whichever build it cached first. A floor release with no entry fails
// the run instead of falling back to the tag.
var controllerImageDigests = map[string]string{
	// unifi-containers network/10.6.109-5.
	"10.6.109": "sha256:a02e0a01da9868895efdeff6398f31e9110f91eaeacf3dd6a3f14a93c724e002",
}

// composeEnv fills UNIFI_TEST_CONTROLLER_IMAGE for compose only when the
// caller hasn't already exported one. WithOsEnv (below) already forwards an
// exported value into compose's own environment, and WithEnv errors if a key
// it's asked to set is already present there — so restating an override here
// would collide with the value WithOsEnv just forwarded. The harness's only
// job is supplying the default when there is nothing to forward.
// effectiveControllerImage is the image this run actually uses: the caller's
// override when there is one, the SDK-derived default otherwise. Start's log
// line and composeEnv both read it, so a run's log cannot name an image
// different from the one it started.
func effectiveControllerImage() string {
	if img := os.Getenv("UNIFI_TEST_CONTROLLER_IMAGE"); img != "" {
		return img
	}
	return DefaultControllerImage()
}

func composeEnv() map[string]string {
	if os.Getenv("UNIFI_TEST_CONTROLLER_IMAGE") != "" {
		return nil
	}
	return map[string]string{"UNIFI_TEST_CONTROLLER_IMAGE": effectiveControllerImage()}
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
func declaredRelease(config *dockerspec.DockerOCIImageConfig, labels []string) string {
	if config == nil {
		return ""
	}
	for _, label := range labels {
		if value := config.Labels[label]; value != "" {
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
// unifi.UnifiVersion]. Start logs what it asked for (effectiveControllerImage)
// before it starts anything; this logs what it got, once there is a
// logged-in client to ask.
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
// and drained before Compose comes down, or the teardown removes the network
// out from under the device containers.
func Start(ctx context.Context, logger Logger, composePath string) (*Controller, error) {
	stack, err := compose.NewDockerCompose(composePath)
	if err != nil {
		return nil, fmt.Errorf("read the compose file: %w", err)
	}
	c := &Controller{stack: stack}

	// Named before the start, so a failed start still records what it tried.
	// A run log that gives only an endpoint reads as though the default image
	// produced the results, whatever actually ran.
	logger.Printf("UniFi controller image: %s", effectiveControllerImage())

	// Compose's own wait is not used: its failure is an opaque "container is
	// unhealthy". waitForHealthy follows the same check, stops at Docker's
	// verdict and reports what it saw; waitForAPI then proves the API the
	// tests drive.
	if err := stack.WithOsEnv().
		WithEnv(composeEnv()).
		Up(ctx, compose.WithRecreate(api.RecreateDiverged)); err != nil {
		logControllerStartupFailure(ctx, logger, stack)
		return c, fmt.Errorf("compose up: %w", err)
	}

	image := effectiveControllerImage()
	config, err := imageConfig(ctx, image)
	if err != nil {
		return c, err
	}
	budget, err := healthBudget(image, config)
	if err != nil {
		return c, err
	}
	if err := waitForHealthy(ctx, logger, stack, budget); err != nil {
		logControllerStartupFailure(ctx, logger, stack)
		if late, findErr := stack.ServiceContainer(ctx, "unifi"); findErr == nil {
			measureLateHealth(logger, late, 10*time.Second)
		}
		return c, err
	}

	container, err := stack.ServiceContainer(ctx, "unifi")
	if err != nil {
		return c, fmt.Errorf("find the controller container: %w", err)
	}
	logSessionEvidence(ctx, logger, container)
	host, err := container.Host(ctx)
	if err != nil {
		return c, fmt.Errorf("controller host: %w", err)
	}
	port, err := container.MappedPort(ctx, "8443/tcp")
	if err != nil {
		return c, fmt.Errorf("controller API port: %w", err)
	}

	c.Endpoint = fmt.Sprintf("https://%s:%s", host, port.Port())
	logger.Printf("UniFi controller endpoint: %s", c.Endpoint)
	credentials := apiCredentials{endpoint: c.Endpoint, user: controllerUser, password: controllerPassword}
	if err := exportProviderEnv(credentials); err != nil {
		return c, err
	}

	client, err := waitForAPI(ctx, logger, credentials)
	if err != nil {
		logControllerStartupFailure(ctx, logger, stack)
		return c, err
	}
	c.Client = client
	if err := verifyControllerVersion(logger, image, declaredRelease(config, standaloneReleaseLabels), client.Version()); err != nil {
		return c, err
	}
	if err := exportControllerVersion(client.Version()); err != nil {
		return c, err
	}

	// Every device the suite drives comes from the herder, which owns device
	// planning and device-container lifecycle only: the network, the
	// controller, adoption and the assertions stay this fixture's job.
	fleet, err := StartDevices(ctx, logger, container)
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
// then Compose. A herder that failed, even after the tests ran, fails Stop:
// a fleet that went away mid-run means some tests ran without devices.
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
	if c.stack == nil {
		return herderErr
	}
	logger.Printf("RUNNING TEAR DOWN")
	// Not the caller's context: teardown has to run even when the context
	// that started everything is already cancelled.
	// The image declares VOLUMEs, and Compose down keeps anonymous volumes
	// unless told otherwise, so every run would leak two.
	options := []compose.StackDownOption{compose.RemoveOrphans(true), compose.RemoveVolumes(true)}
	if removeControllerImages() {
		options = append(options, compose.RemoveImagesLocal)
	}
	return errors.Join(herderErr, c.stack.Down(context.Background(), options...))
}

func removeControllerImages() bool {
	return os.Getenv(envRemoveControllerImages) == "true"
}

// logControllerStartupFailure reports what the controller was doing when its
// healthcheck never went green. Compose says only that the container is
// unhealthy, and teardown removes it, so without this the run leaves nothing
// to diagnose. Every step is best-effort: this runs on a path that has already
// failed, and losing the original error to a diagnostic would be worse than
// reporting nothing.
func logControllerStartupFailure(ctx context.Context, logger Logger, stack compose.ComposeStack) {
	container, err := stack.ServiceContainer(ctx, "unifi")
	if err != nil {
		logger.Printf("controller startup failed and its container is gone: %v", err)
		return
	}
	if state, err := container.State(ctx); err == nil {
		logger.Printf(
			"controller container state: status=%s running=%t exit=%d oom=%t error=%q",
			state.Status, state.Running, state.ExitCode, state.OOMKilled, state.Error,
		)
		if state.Health != nil {
			logger.Printf("controller healthcheck: status=%s failing streak=%d",
				state.Health.Status, state.Health.FailingStreak)
			for _, probe := range state.Health.Log {
				logger.Printf("controller healthcheck probe: exit=%d output=%s",
					probe.ExitCode, strings.TrimSpace(probe.Output))
			}
		}
	}
	logControllerOutputTail(ctx, logger, container)
	logControllerFileTails(logger, container)
}

func logControllerOutputTail(ctx context.Context, logger Logger, container *testcontainers.DockerContainer) {
	readCloser, err := container.Logs(ctx)
	if err != nil {
		logger.Printf("controller logs unavailable: %v", err)
		return
	}
	defer func() { _ = readCloser.Close() }()
	// The controller is chatty; its last lines are the ones that say why
	// startup stalled.
	scanner := bufio.NewScanner(readCloser)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	tail := make([]string, 0, controllerLogTailLines)
	for scanner.Scan() {
		if len(tail) == controllerLogTailLines {
			tail = tail[1:]
		}
		tail = append(tail, scanner.Text())
	}
	for _, line := range tail {
		logger.Printf("controller log: %s", strings.TrimSpace(line))
	}
}

// controllerLogFiles are the controller's own logs. The standalone image does
// not forward them to its output, which stops after the JVM's startup lines,
// so a controller that never accepts a login shows nothing there of why: a
// Mongo that never came up, a startup stall, or slowness under load.
var controllerLogFiles = []struct {
	path  string
	lines int
}{
	{"/usr/lib/unifi/logs/server.log", 200},
	{"/usr/lib/unifi/logs/mongod.log", 50},
}

func logControllerFileTails(logger Logger, container uosExecer) {
	for _, file := range controllerLogFiles {
		// uosExec runs on its own deadline, not the startup one that may
		// just have expired.
		output := uosExec(container, []string{"tail", "-n", strconv.Itoa(file.lines), file.path})
		for _, line := range strings.Split(strings.TrimRight(output, "\n"), "\n") {
			logger.Printf("%s: %s", path.Base(file.path), line)
		}
	}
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
		if n.Purpose == unifi.PurposeWAN && n.WANNetworkGroup != nil &&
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
		Purpose:         unifi.PurposeWAN,
		WANNetworkGroup: util.Ptr("WAN"),
		WANType:         util.Ptr("dhcp"),
	}
	required := unifi.BehaviorFor(version).RequiredOnCreateWhen["Network"]["purpose=wan"]
	if slices.Contains(required, "wan_load_balance_type") {
		wan.WANLoadBalanceType = util.Ptr("failover-only")
	}
	return wan
}
