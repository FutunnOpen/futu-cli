package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/futunn/futu/internal/client"
	"github.com/futunn/futu/internal/dryrun"
	"testing"

	"github.com/futunn/futu/internal/service"
)

func TestSecuritiesOrderIdempotencyFlagsAndPreview(t *testing.T) {
	for _, command := range []string{"buy", "sell", "place", "modify", "cancel"} {
		cmd, _, err := rootCmd.Find([]string{"order", command})
		if err != nil || cmd.Flags().Lookup("client-request-id") == nil {
			t.Fatalf("%s: idempotency flag missing: %v", command, err)
		}
	}
	const key = "request-key_1234567890"
	previews := []map[string]any{
		placeOrderPreview(service.PlaceOrderRequest{ClientRequestID: key}),
		modifyOrderPreview("order-1", service.ModifyOrderRequest{ClientRequestID: key}),
		cancelOrderPreview("order-1", service.CancelOrderRequest{ClientRequestID: key}),
	}
	for _, preview := range previews {
		if preview["client_request_id"] != key {
			t.Fatalf("missing idempotency key in preview: %v", preview)
		}
	}
	if _, present := cancelOrderPreview("order-1", service.CancelOrderRequest{})["client_request_id"]; present {
		t.Fatal("unexpected key in unkeyed preview")
	}
}

func TestSecuritiesOrderBuildersValidateIdempotencyKey(t *testing.T) {
	oldFlags, oldCfg := orderFlags, cfg
	defer func() { orderFlags, cfg = oldFlags, oldCfg }()
	cfg = nil
	orderFlags.account = "account-1"
	orderFlags.exchange = "US"
	orderFlags.qty = "1"
	orderFlags.typ = defaultOrderType
	orderFlags.timeInForce = defaultTimeInForce
	orderFlags.clientRequestID = "invalid"
	if _, err := buildPlaceOrderRequest("US.AAPL", "1", orderSideBuy); err == nil {
		t.Error("place accepted invalid key")
	}
	if _, err := buildModifyOrderRequest(); err == nil {
		t.Error("modify accepted invalid key")
	}
	if _, err := buildCancelOrderRequest(); err == nil {
		t.Error("cancel accepted invalid key")
	}
	const key = "request-key_1234567890"
	orderFlags.clientRequestID = key
	place, err := buildPlaceOrderRequest("US.AAPL", "1", orderSideBuy)
	if err != nil || place.ClientRequestID != key {
		t.Fatalf("place: key=%q err=%v", place.ClientRequestID, err)
	}
	modify, err := buildModifyOrderRequest()
	if err != nil || modify.ClientRequestID != key {
		t.Fatalf("modify: key=%q err=%v", modify.ClientRequestID, err)
	}
	cancel, err := buildCancelOrderRequest()
	if err != nil || cancel.ClientRequestID != key {
		t.Fatalf("cancel: key=%q err=%v", cancel.ClientRequestID, err)
	}
}

func TestCancelIdempotencyPreviewAndSubmit(t *testing.T) {
	oldFlags, oldCfg, oldService, oldFormat := orderFlags, cfg, tradeSvc, outputFormat
	defer func() { orderFlags, cfg, tradeSvc, outputFormat = oldFlags, oldCfg, oldService, oldFormat }()
	calls := 0
	server := newCancelIdempotencyTestServer(t, &calls)
	defer server.Close()
	cfg = nil
	tradeSvc = service.NewTradeService(client.New(server.URL))
	outputFormat = formatJSON
	orderFlags.account = "account-1"
	orderFlags.exchange = "US"
	orderFlags.clientRequestID = "request-key_1234567890"
	orderFlags.execute = ""
	preview := captureStdout(t, func() {
		if err := runCancelOrder(orderCancelCmd, []string{"order-1"}); err != nil {
			t.Fatal(err)
		}
	})
	if calls != 0 || !strings.Contains(preview, orderFlags.clientRequestID) {
		t.Fatalf("preview=%s calls=%d", preview, calls)
	}
	orderFlags.execute = dryrun.OnOrder("cancel", "order-1").Code()
	stderr := captureOrderStderr(t, func() {
		captureStdout(t, func() {
			if err := runCancelOrder(orderCancelCmd, []string{"order-1"}); err != nil {
				t.Fatal(err)
			}
		})
	})
	if calls != 1 || !strings.Contains(stderr, "Idempotent response replayed: true") {
		t.Fatalf("calls=%d stderr=%q", calls, stderr)
	}
}

func newCancelIdempotencyTestServer(t *testing.T, calls *int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.Method != http.MethodDelete || r.URL.Query().Get("exchange") != "US" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["client_request_id"] != "request-key_1234567890" {
			t.Errorf("body=%v err=%v", body, err)
		}
		w.Header().Set("X-Idempotent-Replayed", "true")
		fmt.Fprint(w, `{"s":"ok","d":{}}`)
	}))
}

func TestRetryAfterMessageRequiresIdempotencyKey(t *testing.T) {
	headers := http.Header{"Retry-After": []string{"7"}}
	msg := captureOrderStderr(t, func() { reportOrderIdempotency(headers, fmt.Errorf("busy"), "request-key_1234567890") })
	if !strings.Contains(msg, "Retry after 7 seconds") {
		t.Fatalf("missing wait hint: %q", msg)
	}
	msg = captureOrderStderr(t, func() { reportOrderIdempotency(headers, fmt.Errorf("busy"), "") })
	if len(msg) != 0 {
		t.Fatalf("unexpected unkeyed retry hint: %q", msg)
	}
}

func captureOrderStderr(t *testing.T, fn func()) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = previous; file.Close() }()
	fn()
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
