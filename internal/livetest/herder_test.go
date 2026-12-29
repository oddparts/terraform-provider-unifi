package livetest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"oddparts.dev/unifi-emu/herder"
)

func TestFleetDevicesKeysByRequestOrder(t *testing.T) {
	fleet := []herderFleetMember{
		{Model: "USM8P", Env: "SWITCH_MAC"},
		{Model: "U7PRO", Env: "AP_MAC"},
	}
	got := fleetDevices([]herder.ReadyDevice{
		{Identity: herder.Identity{Index: 0, Model: "USM8P", MAC: "02:aa:bb:cc:dd:ee"}},
		{Identity: herder.Identity{Index: 1, Model: "U7PRO", MAC: "02:aa:bb:cc:dd:ef"}},
	}, fleet)
	if got["SWITCH_MAC"].MAC != "02:aa:bb:cc:dd:ee" {
		t.Errorf("SWITCH_MAC = %q, want the USM8P", got["SWITCH_MAC"].MAC)
	}
	if got["AP_MAC"].MAC != "02:aa:bb:cc:dd:ef" {
		t.Errorf("AP_MAC = %q, want the U7PRO", got["AP_MAC"].MAC)
	}
}

// TestHerderFleetIsWellFormed guards the fleet itself: a duplicate variable or
// a blank field would hand some test an empty MAC and skip it silently.
func TestHerderFleetIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for i, member := range herderFleet {
		if member.Model == "" || member.Env == "" {
			t.Errorf("herderFleet[%d] has a blank Model or Env: %+v", i, member)
		}
		if seen[member.Env] {
			t.Errorf("herderFleet[%d] reuses %s", i, member.Env)
		}
		seen[member.Env] = true
	}
	for _, env := range []string{EnvAccDeviceMAC, EnvAccAPMAC, EnvAccPDUMAC, EnvAccLiveSwitchMAC, EnvAccGatewayMAC} {
		if !seen[env] {
			t.Errorf("no fleet member publishes %s", env)
		}
	}
}

// An unset binary has to fail the suite: the controller starts no devices of
// its own, so a skip would go green having tested nothing.
func TestHerderStartErrorMakesAMissingBinaryFatal(t *testing.T) {
	_, err := herder.Start(herder.Options{})
	if !errors.Is(err, herder.ErrNotConfigured) {
		t.Fatalf("herder.Start with no binary = %v, want ErrNotConfigured", err)
	}
	got := herderStartError(err)
	if !strings.Contains(got.Error(), envHerderBin) {
		t.Errorf("herderStartError() = %q, want it to name %s", got, envHerderBin)
	}

	other := errors.New("exec format error")
	if got := herderStartError(other); !errors.Is(got, other) {
		t.Errorf("herderStartError() = %v, want it to wrap %v", got, other)
	}
}

// fakeRun is a herder run that reports what it was told to.
type fakeRun struct {
	devices  []herder.ReadyDevice
	readyErr error
	runID    string
	stopErr  error
	done     chan struct{}
	err      error
	stops    int
}

func (f *fakeRun) Ready(context.Context) ([]herder.ReadyDevice, error) {
	return f.devices, f.readyErr
}

func (f *fakeRun) Stop() error {
	f.stops++
	return f.stopErr
}

func (f *fakeRun) RunID() string         { return f.runID }
func (f *fakeRun) Done() <-chan struct{} { return f.done }
func (f *fakeRun) Err() error            { return f.err }

func readyFleet() []herder.ReadyDevice {
	out := make([]herder.ReadyDevice, len(herderFleet))
	for i, member := range herderFleet {
		out[i] = herder.ReadyDevice{Identity: herder.Identity{
			Index: i, Model: member.Model, MAC: fmt.Sprintf("02:00:00:00:00:%02x", i),
		}}
	}
	return out
}

// recordedRuns swaps in an empty run list for one test and returns a reader
// for what the test recorded.
func recordedRuns(t *testing.T) func() []string {
	t.Helper()
	herderRunsMu.Lock()
	saved := herderRuns
	herderRuns = nil
	herderRunsMu.Unlock()
	t.Cleanup(func() {
		herderRunsMu.Lock()
		herderRuns = saved
		herderRunsMu.Unlock()
	})
	return func() []string {
		herderRunsMu.Lock()
		defer herderRunsMu.Unlock()
		return append([]string(nil), herderRuns...)
	}
}

// A run that dies before ready may already have created containers, so it
// is stopped on the spot and its id still reaches the leak check.
func TestAwaitFleetStopsAndRecordsARunThatNeverReady(t *testing.T) {
	runs := recordedRuns(t)
	readyErr := &herder.FailedError{FailedEvent: herder.FailedEvent{
		Phase: herder.PhaseHealth, Code: herder.CodeDeviceUnhealthy,
	}}
	run := &fakeRun{readyErr: readyErr, runID: "7f8b1ab4", stopErr: readyErr, done: make(chan struct{})}

	fleet, err := awaitFleet(context.Background(), &fakeLogger{}, run)
	if fleet != nil || !errors.Is(err, readyErr) {
		t.Fatalf("awaitFleet() = %v, %v; want no fleet and the ready failure", fleet, err)
	}
	if run.stops != 1 {
		t.Errorf("Stop called %d times, want 1", run.stops)
	}
	if got := runs(); len(got) != 1 || got[0] != "7f8b1ab4" {
		t.Errorf("recorded runs = %q, want [7f8b1ab4]", got)
	}
}

// A run that never said started has no id, and an empty one would only add
// a selector naming no run to the leak check.
func TestFleetStopRecordsNoEmptyRunID(t *testing.T) {
	runs := recordedRuns(t)
	run := &fakeRun{readyErr: herder.ErrNoTerminalEvent, done: make(chan struct{})}
	if _, err := awaitFleet(context.Background(), &fakeLogger{}, run); err == nil {
		t.Fatal("awaitFleet() error = nil, want the ready failure")
	}
	if got := runs(); len(got) != 0 {
		t.Errorf("recorded runs = %q, want none", got)
	}
}

func TestFleetStopRecordsOnceAndRepeatsItsVerdict(t *testing.T) {
	runs := recordedRuns(t)
	run := &fakeRun{devices: readyFleet(), runID: "7f8b1ab4", done: make(chan struct{})}
	fleet, err := awaitFleet(context.Background(), &fakeLogger{}, run)
	if err != nil {
		t.Fatalf("awaitFleet() = %v", err)
	}
	for _, member := range herderFleet {
		if fleet.devices[member.Env].MAC == "" {
			t.Errorf("no device published for %s", member.Env)
		}
	}
	if got := runs(); len(got) != 0 {
		t.Errorf("recorded runs before stop = %q, want none yet", got)
	}

	run.stopErr = errors.New("herder: no terminal event; killed it")
	close(run.done)
	for range 2 {
		if err := fleet.stop(&fakeLogger{}); !errors.Is(err, run.stopErr) {
			t.Errorf("stop() = %v, want %v", err, run.stopErr)
		}
	}
	if run.stops != 1 {
		t.Errorf("Stop called %d times, want 1", run.stops)
	}
	if got := runs(); len(got) != 1 || got[0] != "7f8b1ab4" {
		t.Errorf("recorded runs = %q, want [7f8b1ab4]", got)
	}
}

// A fleet that fails after ready fails teardown, even on a controller that
// never booted.
func TestControllerStopReturnsAFleetFailure(t *testing.T) {
	recordedRuns(t)
	failed := &herder.FailedError{
		FailedEvent: herder.FailedEvent{Phase: herder.PhaseRuntime, Code: herder.CodeDeviceExited},
		AfterReady:  true,
	}
	c := &Controller{fleet: &deviceFleet{run: &fakeRun{stopErr: failed, done: make(chan struct{})}}}
	if err := c.Stop(&fakeLogger{}); !errors.Is(err, failed) {
		t.Errorf("Stop() = %v, want the fleet failure", err)
	}
}

func TestFleetWatchReportsAFleetThatEndsBeforeStop(t *testing.T) {
	failed := &herder.FailedError{
		FailedEvent: herder.FailedEvent{Phase: herder.PhaseRuntime, Code: herder.CodeDeviceExited},
		AfterReady:  true,
	}
	run := &fakeRun{done: make(chan struct{}), err: failed}
	close(run.done)
	logger := &fakeLogger{}
	(&deviceFleet{run: run}).watch(logger)
	if len(logger.lines) != 1 || !strings.Contains(logger.lines[0], string(herder.CodeDeviceExited)) {
		t.Errorf("watch logged %q, want one line naming %s", logger.lines, herder.CodeDeviceExited)
	}

	stopped := &deviceFleet{run: run}
	stopped.stopping.Store(true)
	logger = &fakeLogger{}
	stopped.watch(logger)
	if len(logger.lines) != 0 {
		t.Errorf("watch logged %q during a stop, want nothing", logger.lines)
	}
}
