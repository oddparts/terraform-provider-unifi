package unifi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// natDuplicateController answers every NAT create with the controller's
// duplicate refusal, in the v2 error shape the SDK decodes into
// "api.err.NatRuleInvalidParameters: duplicate rule_index".
func natDuplicateController(t *testing.T) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/proxy/network/status" {
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.109"}}`))
			return
		}
		if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/nat") {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(
			`{"code":"api.err.NatRuleInvalidParameters","message":"duplicate rule_index"}`))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api
}

func TestNatCreateExplainsADuplicateRuleIndex(t *testing.T) {
	tests := []struct {
		name  string
		sent  *int64
		wants []string
	}{
		{"unset", nil, []string{"sent without one", "counts a missing rule_index as a value"}},
		{"explicit", natIndex(4242), []string{"rule_index 4242", "already uses it"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend := natKitBackend(natDuplicateController(t))
			_, err := backend.Create(context.Background(), "default", &ui.Nat{RuleIndex: tt.sent})
			if err == nil {
				t.Fatal("create succeeded against a controller that refuses it")
			}
			text := resourcekit.DiagErrorText(err)
			for _, want := range append(tt.wants,
				`site "default"`,
				"Set rule_index to a value no other NAT rule on the site uses.",
				"api.err.NatRuleInvalidParameters: duplicate rule_index",
			) {
				if !strings.Contains(text, want) {
					t.Errorf("diagnostic lacks %q:\n%s", want, text)
				}
			}
			var apiErr *ui.APIError
			if !errors.As(err, &apiErr) {
				t.Error("the controller's error is no longer reachable with errors.As")
			}
		})
	}
}

func TestNatDuplicateIndexErrorLeavesOtherErrorsAlone(t *testing.T) {
	other := &ui.APIError{RC: "api.err.NatRuleInvalidNetworkConf", Message: "api.err.NatRuleInvalidNetworkConf"}
	if got := natDuplicateIndexError(other, "default", natIndex(1)); got != error(other) {
		t.Fatalf("natDuplicateIndexError rewrote an unrelated error: %v", got)
	}
	if got := natDuplicateIndexError(nil, "default", nil); got != nil {
		t.Fatalf("natDuplicateIndexError(nil) = %v, want nil", got)
	}
}
