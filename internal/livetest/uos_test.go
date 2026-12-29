package livetest

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

type fakeConsoleLog struct{ logs string }

func (f fakeConsoleLog) Logs(context.Context) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f.logs)), nil
}

func TestWriteUOSSeedLinesKeepsEachSeedLineOnce(t *testing.T) {
	logs := strings.Join([]string{
		"readyz: refusing at stage v2-settle (HTTP 503)",
		"uos-seed-owner: fresh API key accepted after 42s of refusals",
		"uos-seed-owner: fresh API key accepted after 42s of refusals",
		"uos-seed-owner: Network linked to UniFi OS: 2026-12-17T15:53:10Z",
		"uos-seed-owner: probing /api/system",
		"",
	}, "\n")
	var out bytes.Buffer
	writeUOSSeedLines(&out, fakeConsoleLog{logs})
	want := "---- UniFi OS console seed ----\n" +
		"uos-seed-owner: fresh API key accepted after 42s of refusals\n" +
		"uos-seed-owner: Network linked to UniFi OS: 2026-12-17T15:53:10Z\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestWriteUOSSeedLinesReportsAGaveUpAndAnEmptyLog(t *testing.T) {
	var out bytes.Buffer
	writeUOSSeedLines(&out, fakeConsoleLog{"uos-seed-owner gave up: this console will never have an owner or API key; stopping the container (exit 70)\n"})
	if !strings.Contains(out.String(), "uos-seed-owner gave up") {
		t.Errorf("gave-up line missing:\n%s", out.String())
	}
	out.Reset()
	writeUOSSeedLines(&out, fakeConsoleLog{"unrelated\n"})
	if !strings.Contains(out.String(), "(no seed lines in the console log)") {
		t.Errorf("empty log not reported:\n%s", out.String())
	}
}
