package unifi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// A UniFi OS console's refusal of a locale write comes back saying where the
// locale is managed, with the controller's own code kept.
func TestLocaleWriteNoEditNamesTheConsole(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.109"}}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"meta":{"rc":"error","msg":"` + localeNoEdit + `"},"data":[]}`))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}

	_, err = localeKitBackend(api).UpdateFields(
		context.Background(), "default", &settings.Locale{Timezone: "America/New_York"}, "timezone")
	if err == nil {
		t.Fatal("UpdateFields succeeded against a refusing controller")
	}
	for _, want := range []string{"this console manages locale; set it in UniFi OS settings", localeNoEdit} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
	var apiErr *ui.APIError
	if !errors.As(err, &apiErr) {
		t.Error("the controller's error is no longer reachable with errors.As")
	}
}

func TestLocaleWriteErrorLeavesOtherErrorsAlone(t *testing.T) {
	other := &ui.APIError{RC: "api.err.Invalid", Message: "api.err.Invalid"}
	if got := localeWriteError(other); got != error(other) {
		t.Fatalf("localeWriteError rewrote an unrelated error: %v", got)
	}
	if got := localeWriteError(nil); got != nil {
		t.Fatalf("localeWriteError(nil) = %v, want nil", got)
	}
}
