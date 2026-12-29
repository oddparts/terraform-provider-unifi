package livetest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
	"github.com/testcontainers/testcontainers-go"
)

// Labels Testcontainers and the herder put on what they create. The
// Testcontainers names live in an internal package, so they are copied.
const (
	labelSession   = "org.testcontainers.sessionId"
	labelReaper    = "org.testcontainers.reaper"
	labelHerderRun = "io.unifi-emu.herder.run"
)

// dockerLister is the part of the Docker client the leak check needs.
type dockerLister interface {
	ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error)
	VolumeList(context.Context, client.VolumeListOptions) (client.VolumeListResult, error)
}

var (
	herderRunsMu sync.Mutex
	herderRuns   []string
)

// recordHerderRun keeps the run id every device container of that herder
// carries. The herder runs its own Testcontainers session, so its devices
// are not found by this process's session label.
func recordHerderRun(id string) {
	herderRunsMu.Lock()
	defer herderRunsMu.Unlock()
	herderRuns = append(herderRuns, id)
}

// logSessionEvidence logs the session label Docker reports for a container
// the harness started, and this session's reaper, so a run log shows both
// rather than the value the harness expected.
func logSessionEvidence(ctx context.Context, logger Logger, c testcontainers.Container) {
	inspect, err := c.Inspect(ctx)
	if err != nil {
		logger.Printf("inspect %s for its session label: %v", c.GetContainerID(), err)
		return
	}
	logger.Printf("container %s (%.12s) carries %s=%q",
		inspect.Name, inspect.ID, labelSession, inspect.Config.Labels[labelSession])

	docker, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		logger.Printf("docker client: %v", err)
		return
	}
	defer docker.Close()
	session := testcontainers.SessionID()
	reapers, err := docker.ContainerList(ctx, client.ContainerListOptions{
		Filters: make(client.Filters).Add("name", "reaper_"+session).Add("label", labelSession+"="+session),
	})
	switch {
	case err != nil:
		logger.Printf("look up the reaper for session %s: %v", session, err)
	case len(reapers.Items) == 0:
		logger.Printf("no running reaper_%s: this session has no reaper", session)
	default:
		logger.Printf("session %s reaper: %s (%.12s)", session, reapers.Items[0].Names, reapers.Items[0].ID)
	}
}

// CheckLeaks fails when anything this process's harness started is still
// there after its teardown: containers and volumes in this Testcontainers
// session, and the herder's device containers. The session's reaper is not
// a leak; it outlives the process by design and removes itself.
func CheckLeaks(ctx context.Context) error {
	docker, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		return fmt.Errorf("docker client: %w", err)
	}
	defer docker.Close()
	herderRunsMu.Lock()
	runs := append([]string(nil), herderRuns...)
	herderRunsMu.Unlock()
	return checkLeaks(ctx, docker, testcontainers.SessionID(), runs, 6, 5*time.Second)
}

// checkLeaks polls, since a removal Docker accepted can still be finishing.
func checkLeaks(ctx context.Context, l dockerLister, session string, runs []string, attempts int, interval time.Duration) error {
	for attempt := 1; ; attempt++ {
		left, err := leftovers(ctx, l, session, runs)
		if err != nil {
			return err
		}
		if len(left) == 0 {
			return nil
		}
		if attempt >= attempts {
			return fmt.Errorf("left behind after teardown: %s", strings.Join(left, ", "))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func leftovers(ctx context.Context, l dockerLister, session string, runs []string) ([]string, error) {
	var left []string
	selectors := []string{labelSession + "=" + session}
	for _, run := range runs {
		selectors = append(selectors, labelHerderRun+"="+run)
	}
	for _, selector := range selectors {
		listed, err := l.ContainerList(ctx, client.ContainerListOptions{
			All: true, Filters: make(client.Filters).Add("label", selector),
		})
		if err != nil {
			return nil, fmt.Errorf("list containers labelled %s: %w", selector, err)
		}
		for _, c := range listed.Items {
			if c.Labels[labelReaper] != "true" {
				left = append(left, fmt.Sprintf("container %s %.12s (%s)", strings.Join(c.Names, ","), c.ID, selector))
			}
		}
	}
	volumes, err := l.VolumeList(ctx, client.VolumeListOptions{
		Filters: make(client.Filters).Add("label", selectors[0]),
	})
	if err != nil {
		return nil, fmt.Errorf("list volumes labelled %s: %w", selectors[0], err)
	}
	for _, v := range volumes.Items {
		left = append(left, fmt.Sprintf("volume %s (%s)", v.Name, selectors[0]))
	}
	return left, nil
}
