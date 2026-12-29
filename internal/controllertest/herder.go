package controllertest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/testcontainers/testcontainers-go"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/unifi-emu/herder"
)

// unifi-emu-herder is a foreground process that starts fake UniFi devices
// as Docker containers on a network the caller already owns: this harness
// owns the network, the controller, adoption and the assertions, while the
// herder owns only device planning and container lifecycle. Its supported
// integration surface is the versioned NDJSON protocol on stdout, which
// unifi-emu's herder package runs and reads for this harness; stderr is
// diagnostics and device logs, never parsed here.
//
// The two herder coordinates share go-unifi's names on purpose, since both
// repositories drive the same process against the same controller images.
const (
	// envHerderBin points at the unifi-emu-herder binary. The acceptance
	// suite cannot run without it: the controller starts with no devices of
	// its own, so every device under test comes from here.
	envHerderBin = "UNIFI_TEST_HERDER_BIN"
	// envHerderSyntheticImage overrides the public synthetic image. A
	// development herder build has no compiled default and needs it; a
	// release build carries a version-matched one.
	envHerderSyntheticImage = "UNIFI_TEST_HERDER_SYNTHETIC_IMAGE"
)

// The MACs the fleet publishes to the tests. These stay UNIFI_ACC_*: they are
// this provider's own test inputs, not part of the shared herder contract.
const (
	EnvAccDeviceMAC = "UNIFI_ACC_DEVICE_MAC"
	EnvAccAPMAC     = "UNIFI_ACC_AP_MAC"
)

// herderFleetMember is one device every acceptance run starts.
type herderFleetMember struct {
	Model string
	// Env is the variable this device's MAC reaches the tests through.
	Env string
	// Adopt asks the harness to adopt this device before any test runs.
	// Adoption is the caller's job, never the herder's, and whether it
	// happens up front is a per-device decision: a device that is the
	// subject of an adoption test must be left pending.
	Adopt bool
}

// herderFleet is the fixed fleet the acceptance suite runs against. It is not
// configurable: the tests name the devices they need through the constants
// above, so a fleet that varied with the environment would only mean tests
// that pass on one runner and skip on another.
var herderFleet = []herderFleetMember{
	{
		// A switch, left pending on purpose. unifi_device's allow_adoption
		// is exactly what TestAccDeviceFramework_basic drives, so adopting
		// it here would decide the result before the test starts.
		Model: "USM8P",
		Env:   EnvAccDeviceMAC,
		Adopt: false,
	},
	{
		// An access point, adopted up front. The controller rejects AP
		// group membership for any device it has not adopted, so for
		// TestAccAPGroupFramework_withDevices an adopted AP is a
		// precondition rather than the subject.
		Model: "U7PRO",
		Env:   EnvAccAPMAC,
		Adopt: true,
	},
}

// controllerInformPort is the port devices inform the controller on. The
// Compose controller reports it as inform_port and publishes it.
const controllerInformPort = 8080

// herderRun is the part of *herder.Run the harness drives, so the glue
// around it can be tested without a herder process.
type herderRun interface {
	Ready(context.Context) ([]herder.ReadyDevice, error)
	Stop() error
	RunID() string
	Done() <-chan struct{}
	Err() error
}

// deviceFleet is one running unifi-emu-herder child and the devices it
// started.
type deviceFleet struct {
	run herderRun
	// devices maps each fleet member's variable to the device it resolved to.
	devices map[string]herder.ReadyDevice

	stopping atomic.Bool
	stopOnce sync.Once
	stopErr  error
}

// StartDevices starts the herder against the Compose controller and
// blocks until its ready event names every device in the fleet. A missing
// herder binary is fatal, not a skip: the controller starts with no devices,
// so a suite without one would go green having tested nothing.
func StartDevices(
	ctx context.Context,
	logger Logger,
	controller *testcontainers.DockerContainer,
) (*deviceFleet, error) {
	network, informURL, err := controllerInformEndpoint(ctx, controller)
	if err != nil {
		return nil, err
	}

	requested := make([]herder.RequestDevice, len(herderFleet))
	models := make([]string, len(herderFleet))
	for i, member := range herderFleet {
		requested[i] = herder.RequestDevice{Model: member.Model}
		models[i] = member.Model
	}
	opts := herder.Options{
		Binary:         os.Getenv(envHerderBin),
		Network:        network,
		InformURL:      informURL,
		Devices:        requested,
		SyntheticImage: os.Getenv(envHerderSyntheticImage),
		// Diagnostics and aggregated device logs, forwarded as they are
		// written so they interleave with the rest of the run log. Nothing
		// here is parsed: only the protocol events on stdout are stable.
		OnStderr: func(line string) { logger.Printf("herder: %s", line) },
	}

	logger.Printf(
		"Starting %s on network %s informing %s (fleet %s)",
		opts.Binary, network, informURL, strings.Join(models, ", "),
	)
	// The child is deliberately not tied to ctx: it must outlive a cancelled
	// setup context so its own SIGTERM cleanup still removes the containers.
	run, err := herder.Start(opts)
	if err != nil {
		return nil, herderStartError(err)
	}
	return awaitFleet(ctx, logger, run)
}

// herderStartError makes an unset UNIFI_TEST_HERDER_BIN the failure it is
// for this suite. The client leaves skip-or-fail to the caller.
func herderStartError(err error) error {
	if errors.Is(err, herder.ErrNotConfigured) {
		return fmt.Errorf(
			"%s is not set: the controller starts no devices of its own, so the "+
				"acceptance suite has nothing to drive", envHerderBin,
		)
	}
	return fmt.Errorf("start the herder: %w", err)
}

// awaitFleet waits for the run to report ready and pairs its devices with
// the fleet. A run that never gets there is stopped before returning, so
// its containers go and its run id still reaches the leak check.
func awaitFleet(ctx context.Context, logger Logger, run herderRun) (*deviceFleet, error) {
	f := &deviceFleet{run: run}
	ready, err := run.Ready(ctx)
	if err != nil {
		if stopErr := f.stop(logger); stopErr != nil {
			logger.Printf("stop the herder after a failed start: %v", stopErr)
		}
		return nil, fmt.Errorf("herder did not report ready: %w", err)
	}
	f.devices = fleetDevices(ready, herderFleet)
	for _, member := range herderFleet {
		d := f.devices[member.Env]
		logger.Printf(
			"✓ herder ready: %s %s (serial %s, name %s) at %s -> %s",
			d.Model, d.MAC, d.Serial, d.Name, d.IP, member.Env,
		)
	}
	go f.watch(logger)
	return f, nil
}

// watch reports a fleet that ends while the tests are still running, at the
// point it happens, so the tests failing from then on read as what they
// are. Stop returns the same failure, which is what fails the run.
func (f *deviceFleet) watch(logger Logger) {
	<-f.run.Done()
	if f.stopping.Load() {
		return
	}
	logger.Printf("FAIL: the herder's fleet ended before teardown: %v", f.run.Err())
}

// stop ends the run and records its id for the leak check. Compose
// teardown must not start until this returns: removing the network first
// would pull it out from under the device containers.
//
// The error covers the whole run, so a fleet that failed after ready, a
// herder that had to be killed and an unclean exit all come back here.
func (f *deviceFleet) stop(logger Logger) error {
	f.stopOnce.Do(func() {
		f.stopping.Store(true)
		logger.Printf("Stopping the herder")
		f.stopErr = f.run.Stop()
		// Recorded after Stop, which is the latest it can be learned: the
		// id stays set however the run ended, so a run that failed or was
		// killed before ready is still checked.
		if id := f.run.RunID(); id != "" {
			recordHerderRun(id)
		}
		if f.stopErr == nil {
			logger.Printf("✓ herder exited cleanly; every device container is gone")
		}
	})
	return f.stopErr
}

// controllerInformEndpoint reads the Compose network the controller is on and
// the canonical IPv4 inform URL to point devices at.
func controllerInformEndpoint(
	ctx context.Context,
	controller *testcontainers.DockerContainer,
) (network, informURL string, err error) {
	inspect, err := controller.Inspect(ctx)
	if err != nil {
		return "", "", fmt.Errorf("inspect the controller container: %w", err)
	}
	addresses := make(map[string]string, len(inspect.NetworkSettings.Networks))
	for name, endpoint := range inspect.NetworkSettings.Networks {
		addresses[name] = endpoint.IPAddress.String()
	}
	return informEndpoint(addresses)
}

// informEndpoint turns the controller's network attachments into the network
// name to start devices on and the inform URL to point them at.
//
// The URL must be exactly http://<canonical-IPv4-literal>:<port>/inform: a
// device container resolves nothing, and the controller rejects an inform
// whose host is not an address it recognizes. It also has to be the address
// the controller advertises for inform after adoption, or devices adopt and
// then stall. A controller on exactly one network has exactly one address to
// advertise, so that is the one requirement checked here; more than one
// attachment makes the advertised address a guess and is refused.
func informEndpoint(addresses map[string]string) (network, informURL string, err error) {
	names := slices.Sorted(maps.Keys(addresses))
	if len(names) != 1 {
		return "", "", fmt.Errorf(
			"the controller container is attached to %d networks (%s), so the address it "+
				"advertises for inform is ambiguous; it must be on exactly one",
			len(names), strings.Join(names, ", "),
		)
	}

	name := names[0]
	ip := net.ParseIP(addresses[name])
	if ip == nil || ip.To4() == nil {
		return "", "", fmt.Errorf(
			"the controller address %q on network %s is not an IPv4 literal",
			addresses[name], name,
		)
	}
	return name, fmt.Sprintf("http://%s:%d/inform", ip.To4(), controllerInformPort), nil
}

// fleetDevices keys the ready devices by the variable each fleet member
// publishes its MAC through. Ready returns them in request order, having
// already checked each one's index, model and MAC against the request, so
// device i is fleet member i.
func fleetDevices(
	devices []herder.ReadyDevice,
	fleet []herderFleetMember,
) map[string]herder.ReadyDevice {
	out := make(map[string]herder.ReadyDevice, len(fleet))
	for i, member := range fleet {
		out[member.Env] = devices[i]
	}
	return out
}

// readyHerderDevice waits for the controller to list a started device and,
// for a fleet member marked Adopt, adopts it and waits for it to connect.
//
// The ready event only says the container is healthy; seeing the device is
// what proves its inform URL reaches the controller, so a mis-derived address
// fails here instead of inside an acceptance test. A device some test adopts
// itself must be left pending, or the test measures nothing.
func readyHerderDevice(
	ctx context.Context,
	logger Logger,
	client *unifi.ApiClient,
	member herderFleetMember,
	mac string,
) error {
	logger.Printf("Waiting for the controller to see %s...", mac)
	device, err := client.WaitForDeviceSeen(ctx, "default", mac)
	if err != nil {
		return err
	}
	logger.Printf("✓ controller sees %s (state %s)", mac, device.State)
	if !member.Adopt {
		return nil
	}

	logger.Printf("Adopting %s as a test precondition...", mac)
	if err := client.AdoptDeviceWithRetry(ctx, "default", mac); err != nil {
		return err
	}
	if _, err := client.WaitForDeviceConnected(ctx, "default", mac); err != nil {
		return err
	}
	logger.Printf("✓ %s adopted and connected", mac)
	return nil
}
