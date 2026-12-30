package livetest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"oddparts.dev/unifi-containers/testkit"
)

// DefaultUOSUpgradeImage is UniFi OS Server 6.0.24 seeded on Network
// 10.6.109 with 11.1.61 staged for an offline in-place upgrade. Pinned by
// digest: the tag slides.
const DefaultUOSUpgradeImage = "ghcr.io/oddparts/unifi-os-server:11.1.61-uos6.0.24-upgrade" +
	"@sha256:8daca7ad434b30487857389b4667c1a93b5cc5f0a74fc326c3cbeb86c1f5d3df"

// IDMapping is one row of the migrator's own old-to-new id table.
type IDMapping struct {
	Type   string `json:"type"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// UOSConsole is a running UniFi OS console. The upgrade image starts on
// Network 10.6.109 and can be upgraded in place to 11.1.61; the seeded image
// starts on 11.1.61.
type UOSConsole struct {
	booted *testkit.Controller
	// APIURL is the console root the provider is pointed at; it changes if a
	// restart moves the published port.
	APIURL string
	APIKey string
}

// UOSBoot is the longest a console boot can take. A test that boots one sizes
// its context as this plus its own work.
const UOSBoot = testkit.UOSBoot

// StartUOSConsole boots image. The console is usable for Stop even when the
// boot failed.
func StartUOSConsole(ctx context.Context, logf func(string, ...any), image string) (*UOSConsole, error) {
	booted, err := testkit.Run(ctx, testkit.Options{
		Image: image,
		Logf:  redactingLogf(logf),
		// Without it systemd remounts / read-only on shutdown; older images
		// do not set it themselves.
		Env: map[string]string{"container": "docker"},
	})
	if err != nil {
		return &UOSConsole{}, err
	}
	return &UOSConsole{booted: booted, APIURL: booted.RootURL, APIKey: booted.APIKey}, nil
}

// seedKey is the console's API key as some seeds print it, which the boot
// diagnostics of a failed start copy from the container's log.
var seedKey = regexp.MustCompile(`(API key (?:from \S+|'[^']*'): )[A-Za-z0-9._-]+`)

func redactingLogf(logf func(string, ...any)) func(string, ...any) {
	return func(format string, args ...any) {
		logf("%s", seedKey.ReplaceAllString(fmt.Sprintf(format, args...), "${1}[REDACTED]"))
	}
}

// Upgrade runs the image's offline in-place upgrade to the staged Network
// release and re-reads the console's port and API key. The upgrade command
// returns 0 only once the migrator has stamped the new release and the new
// application is serving, so its exit status is the readiness signal.
// /readyz is not: its markers latch for the container's life and survive an
// in-place upgrade, so it answers 200 before, during and after the
// migration.
func (u *UOSConsole) Upgrade(ctx context.Context) error {
	upgrade := u.booted.Interface.Upgrade
	if upgrade == nil {
		return fmt.Errorf("%s offers no in-place upgrade", u.booted.Image)
	}
	code, out, err := u.booted.Container.Exec(ctx, upgrade.Command, tcexec.Multiplexed())
	if err != nil {
		return fmt.Errorf("run the upgrade: %w", err)
	}
	if code != 0 {
		output, _ := io.ReadAll(out)
		return fmt.Errorf("upgrade exited %d: %s", code, output)
	}
	if err := u.booted.Refresh(ctx); err != nil {
		return err
	}
	u.APIURL, u.APIKey = u.booted.RootURL, u.booted.APIKey
	return nil
}

// IDMapping returns the migrator's old-to-new id table the upgrade wrote.
func (u *UOSConsole) IDMapping(ctx context.Context) ([]IDMapping, error) {
	upgrade := u.booted.Interface.Upgrade
	if upgrade == nil {
		return nil, fmt.Errorf("%s offers no in-place upgrade", u.booted.Image)
	}
	rc, err := u.booted.Container.CopyFileFromContainer(ctx, upgrade.IDMappingFile)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", upgrade.IDMappingFile, err)
	}
	defer rc.Close()
	var rows []IDMapping
	if err := json.NewDecoder(rc).Decode(&rows); err != nil {
		return nil, fmt.Errorf("decode %s: %w", upgrade.IDMappingFile, err)
	}
	return rows, nil
}

// Stop removes the console and its anonymous volumes: each one is a few GB,
// and leaked volumes filled the shared VM's disk once already.
func (u *UOSConsole) Stop(ctx context.Context) error {
	if u == nil || u.booted == nil {
		return nil
	}
	writeUOSSeedLines(os.Stderr, u.booted.Container)
	return u.booted.Terminate(ctx)
}

// uosLogger is the container's log stream.
type uosLogger interface {
	Logs(ctx context.Context) (io.ReadCloser, error)
}

// uosSeedMarkers pick the owner seed's own account of the boot out of the
// console's log: how long the fresh API key was refused, when Network linked
// to UniFi OS, and whether the seed gave up. Stop removes the container and
// its log with it, so on a passing run these lines are otherwise lost, and
// with them how close the boot came to its budget.
var uosSeedMarkers = []string{
	"fresh API key accepted after",
	"Network linked to UniFi OS",
	"uos-seed-owner gave up",
}

// writeUOSSeedLines copies the seed lines from the console's log, once each:
// the seed prints to the console and the entrypoint also tails its log file,
// so every line can appear twice.
func writeUOSSeedLines(w io.Writer, l uosLogger) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	fmt.Fprintf(w, "---- UniFi OS console seed ----\n")
	rc, err := l.Logs(ctx)
	if err != nil {
		fmt.Fprintf(w, "(logs failed: %v)\n", err)
		return
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		fmt.Fprintf(w, "(read failed: %v)\n", err)
		return
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if seen[line] || !slices.ContainsFunc(uosSeedMarkers, func(m string) bool { return strings.Contains(line, m) }) {
			continue
		}
		seen[line] = true
		fmt.Fprintln(w, line)
	}
	if len(seen) == 0 {
		fmt.Fprintln(w, "(no seed lines in the console log)")
	}
}
