package livetest

import "testing"

func TestLaneFromEnv(t *testing.T) {
	for value, want := range map[string]string{
		"":           LaneStandalone,
		"standalone": LaneStandalone,
		"UOS":        LaneUOS,
	} {
		t.Setenv(envLane, value)
		got, err := LaneFromEnv()
		if err != nil || got != want {
			t.Errorf("%s=%q: LaneFromEnv() = %q, %v; want %q", envLane, value, got, err, want)
		}
	}
	t.Setenv(envLane, "11")
	if got, err := LaneFromEnv(); err == nil {
		t.Errorf("%s=11: LaneFromEnv() = %q, want an error naming the lanes", envLane, got)
	}
}

func TestUOSFixtureFromEnv(t *testing.T) {
	t.Setenv("UNIFI_TEST_UOS_IMAGE", "")
	for value, want := range map[string]uosFixture{
		"":             {image: DefaultUOSConsoleImage},
		"seeded":       {image: DefaultUOSConsoleImage},
		"Migrated":     {image: UOSMigratedImage, devices: true},
		"migrated-zbf": {image: UOSMigratedZBFImage, devices: true},
	} {
		t.Setenv(envUOSFixture, value)
		got, err := uosFixtureFromEnv()
		if err != nil || got != want {
			t.Errorf("%s=%q: uosFixtureFromEnv() = %+v, %v; want %+v", envUOSFixture, value, got, err, want)
		}
	}
	t.Setenv(envUOSFixture, "zbf")
	if got, err := uosFixtureFromEnv(); err == nil {
		t.Errorf("%s=zbf: uosFixtureFromEnv() = %+v, want an error naming the fixtures", envUOSFixture, got)
	}
}

func TestUOSFixtureImageHonoursTheOverride(t *testing.T) {
	t.Setenv(envUOSFixture, UOSFixtureMigrated)
	t.Setenv("UNIFI_TEST_UOS_IMAGE", "example.invalid/uos:pinned")
	got, err := uosFixtureFromEnv()
	want := uosFixture{image: "example.invalid/uos:pinned", devices: true}
	if err != nil || got != want {
		t.Errorf("uosFixtureFromEnv() = %+v, %v; want %+v: the override replaces the image only", got, err, want)
	}
}
