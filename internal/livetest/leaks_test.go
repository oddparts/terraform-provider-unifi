package livetest

import (
	"context"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

// fakeLister answers label filters from a fixed host. vanishAfter removes an
// object once it has been listed that many times, as a removal Docker
// accepted finishes.
type fakeLister struct {
	containers  []container.Summary
	volumes     []volume.Volume
	vanishAfter map[string]int
	listed      map[string]int
}

func matches(labels map[string]string, f client.Filters) bool {
	for selector := range f["label"] {
		k, v, _ := strings.Cut(selector, "=")
		if labels[k] != v {
			return false
		}
	}
	return true
}

func (f *fakeLister) gone(id string) bool {
	if f.listed == nil {
		f.listed = map[string]int{}
	}
	limit, ok := f.vanishAfter[id]
	if ok && f.listed[id] >= limit {
		return true
	}
	f.listed[id]++
	return false
}

func (f *fakeLister) ContainerList(_ context.Context, o client.ContainerListOptions) (client.ContainerListResult, error) {
	var out client.ContainerListResult
	for _, c := range f.containers {
		if matches(c.Labels, o.Filters) && !f.gone(c.ID) {
			out.Items = append(out.Items, c)
		}
	}
	return out, nil
}

func (f *fakeLister) VolumeList(_ context.Context, o client.VolumeListOptions) (client.VolumeListResult, error) {
	var out client.VolumeListResult
	for _, v := range f.volumes {
		if matches(v.Labels, o.Filters) && !f.gone(v.Name) {
			out.Items = append(out.Items, v)
		}
	}
	return out, nil
}

func ctr(id string, labels ...string) container.Summary {
	l := map[string]string{"org.testcontainers": "true"}
	for _, kv := range labels {
		k, v, _ := strings.Cut(kv, "=")
		l[k] = v
	}
	return container.Summary{ID: id, Names: []string{"/" + id}, Labels: l}
}

const (
	mine   = labelSession + "=mine"
	theirs = labelSession + "=theirs"
	myRun  = labelHerderRun + "=0a1b2c3d"
)

// otherJob is what a second job on the same host leaves running.
var otherJob = []container.Summary{
	ctr("their-controller", theirs),
	ctr("their-reaper", theirs, labelReaper+"=true"),
	ctr("their-device", labelSession+"=their-herder", labelHerderRun+"=ffffffff"),
}

func check(l dockerLister) error {
	return checkLeaks(context.Background(), l, "mine", []string{"0a1b2c3d"}, 3, 0)
}

func TestCheckLeaks(t *testing.T) {
	t.Run("a clean host passes", func(t *testing.T) {
		if err := check(&fakeLister{}); err != nil {
			t.Error(err)
		}
	})

	t.Run("another job's objects are not ours", func(t *testing.T) {
		l := &fakeLister{
			containers: otherJob,
			volumes:    []volume.Volume{{Name: "their-vol", Labels: map[string]string{labelSession: "theirs"}}},
		}
		if err := check(l); err != nil {
			t.Error(err)
		}
	})

	t.Run("this session's reaper is not a leak", func(t *testing.T) {
		l := &fakeLister{containers: []container.Summary{ctr("reaper_mine", mine, labelReaper+"=true")}}
		if err := check(l); err != nil {
			t.Error(err)
		}
	})

	t.Run("leftovers of ours fail and are named", func(t *testing.T) {
		l := &fakeLister{
			containers: append([]container.Summary{
				ctr("my-controller", mine),
				ctr("my-device", labelSession+"=my-herder", myRun),
			}, otherJob...),
			volumes: []volume.Volume{{Name: "my-vol", Labels: map[string]string{labelSession: "mine"}}},
		}
		err := check(l)
		if err == nil {
			t.Fatal("checkLeaks passed with this run's objects still on the host")
		}
		for _, want := range []string{"my-controller", "my-device", "my-vol"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the error does not name %s: %v", want, err)
			}
		}
		if strings.Contains(err.Error(), "their") {
			t.Errorf("the error names another job's object: %v", err)
		}
	})

	t.Run("an object removed during the poll passes", func(t *testing.T) {
		l := &fakeLister{
			containers:  []container.Summary{ctr("my-controller", mine)},
			vanishAfter: map[string]int{"my-controller": 2},
		}
		if err := check(l); err != nil {
			t.Error(err)
		}
		if l.listed["my-controller"] != 2 {
			t.Errorf("listed %d times before it went, want 2", l.listed["my-controller"])
		}
	})
}
