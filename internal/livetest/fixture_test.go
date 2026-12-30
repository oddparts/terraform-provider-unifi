package livetest

import (
	"fmt"
	"strings"
	"testing"
)

func TestConsoleLogLosesTheSeedKey(t *testing.T) {
	const key = "sentinelKEY_0123456789-abcdef"
	var logged string
	logf := redactingLogf(func(format string, args ...any) { logged += fmt.Sprintf(format, args...) })
	logf("%s:\n%s", "container log", "uos-seed-owner: reusing API key from /unifi/api-key: "+key+
		"\nuos-seed-owner: minted API key 'unifi-containers-seeded': "+key+" -> /unifi/api-key\nready\n")
	if strings.Contains(logged, key) || !strings.Contains(logged, "ready") {
		t.Errorf("logged:\n%s", logged)
	}
}
