package livetest

import (
	"os"

	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/unifi-containers/testkit"
)

// DefaultControllerImage is the emulated controller the standalone lane runs
// against when UNIFI_TEST_CONTROLLER_IMAGE is unset: the -sim build of the
// oldest release the SDK serves. Network 11 has no standalone build, so the
// newest release runs on a UniFi OS console instead (see StartUOSLane).
// Bumping the SDK moves the image with it; nothing else in this repository
// names the version.
func DefaultControllerImage() string {
	digest, ok := controllerImageDigests[unifi.FloorVersion]
	if !ok {
		panic("livetest: no pinned controller image digest for floor release " + unifi.FloorVersion)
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

// effectiveControllerImage is the caller's override when there is one, the
// SDK-derived default otherwise.
func effectiveControllerImage() string {
	if img := os.Getenv("UNIFI_TEST_CONTROLLER_IMAGE"); img != "" {
		return img
	}
	return DefaultControllerImage()
}

func standaloneOptions(logger Logger, image string) testkit.Options {
	return testkit.Options{Image: image, Logf: logger.Printf, Env: map[string]string{
		"TZ": "Etc/UTC",
		// The controller's own log is the only evidence of a failed boot.
		"UNIFI_STDOUT": "true",
	}}
}
