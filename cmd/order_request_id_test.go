package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/futunn/futu/internal/client"
	"github.com/futunn/futu/internal/dryrun"
	"github.com/futunn/futu/internal/service"
)

var orderUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestPrepareClientRequestID(t *testing.T) {
	var output bytes.Buffer
	generated, err := prepareClientRequestID("", bytes.NewReader(make([]byte, uuidLength)), &output)
	if err != nil || generated != "00000000-0000-4000-8000-000000000000" || !strings.Contains(output.String(), generated) {
		t.Fatalf("generated=%q output=%q err=%v", generated, output.String(), err)
	}
	output.Reset()
	provided := "customer-request-key-123"
	got, err := prepareClientRequestID(provided, bytes.NewReader(nil), &output)
	if err != nil || got != provided || output.Len() != 0 {
		t.Fatalf("provided=%q output=%q err=%v", got, output.String(), err)
	}
	if _, err := prepareClientRequestID("", bytes.NewReader(nil), &output); err == nil {
		t.Error("randomness failure not returned")
	}
	if _, err := prepareClientRequestID("", bytes.NewReader(make([]byte, uuidLength)), failingRequestIDWriter{}); err == nil {
		t.Error("output failure not returned")
	}
}

type failingRequestIDWriter struct{}

func (failingRequestIDWriter) Write([]byte) (int, error) { return 0, errors.New("output unavailable") }

type autoIDCase struct {
	name   string
	method string
	code   string
	invoke func() error
}

func automaticIDCases() []autoIDCase {
	buyCode := dryrun.Order("BUY", "US.AAPL", "1", "").Code()
	sellCode := dryrun.Order("SELL", "US.AAPL", "1", "").Code()
	return []autoIDCase{
		{"buy", http.MethodPost, buyCode, func() error { return runPlaceOrder(orderBuyCmd, []string{"US.AAPL", "1"}, orderSideBuy) }},
		{"sell", http.MethodPost, sellCode, func() error { return runPlaceOrder(orderSellCmd, []string{"US.AAPL", "1"}, orderSideSell) }},
		{"place", http.MethodPost, buyCode, func() error { return runGenericPlaceOrder(orderPlaceCmd, []string{"1"}) }},
		{"modify", http.MethodPut, dryrun.Replace("order-1", "1", "").Code(), func() error { return runModifyOrder(orderModifyCmd, []string{"order-1"}) }},
		{"cancel", http.MethodDelete, dryrun.OnOrder("cancel", "order-1").Code(), func() error { return runCancelOrder(orderCancelCmd, []string{"order-1"}) }},
	}
}

func TestOrderCommandsGenerateAndReuseUUID(t *testing.T) {
	seen := map[string]bool{}
	for _, tc := range automaticIDCases() {
		t.Run(tc.name, func(t *testing.T) {
			key := exerciseAutomaticOrderID(t, tc)
			if seen[key] {
				t.Fatalf("UUID reused between separate operations: %s", key)
			}
			seen[key] = true
		})
	}
}

func exerciseAutomaticOrderID(t *testing.T, tc autoIDCase) string {
	t.Helper()
	oldFlags, oldCfg, oldService, oldFormat := orderFlags, cfg, tradeSvc, outputFormat
	defer func() { orderFlags, cfg, tradeSvc, outputFormat = oldFlags, oldCfg, oldService, oldFormat }()
	var keys []string
	server := automaticIDServer(t, tc.method, &keys)
	defer server.Close()
	cfg = nil
	tradeSvc = service.NewTradeService(client.New(server.URL))
	outputFormat = formatJSON
	orderFlags.account, orderFlags.exchange, orderFlags.qty = "account-1", "US", "1"
	orderFlags.typ, orderFlags.timeInForce, orderFlags.subAccount = defaultOrderType, defaultTimeInForce, "sub-1"
	orderFlags.symbol, orderFlags.side, orderFlags.clientRequestID = "US.AAPL", "BUY", ""
	orderFlags.execute = tc.code
	var runErr error
	stderr := captureOrderStderr(t, func() { captureStdout(t, func() { runErr = tc.invoke() }) })
	if runErr != nil || len(keys) != 2 || keys[0] != keys[1] || !orderUUIDPattern.MatchString(keys[0]) {
		t.Fatalf("keys=%v err=%v", keys, runErr)
	}
	if !strings.Contains(stderr, "Client request ID: "+keys[0]) {
		t.Fatalf("generated ID not reported: %q", stderr)
	}
	return keys[0]
}

func automaticIDServer(t *testing.T, method string, keys *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			t.Errorf("method=%s, want %s", r.Method, method)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		key, _ := body["client_request_id"].(string)
		*keys = append(*keys, key)
		if len(*keys) == 1 {
			http.Error(w, "temporary failure", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, `{"s":"ok","d":{"order_id":"order-1"}}`)
	}))
}

func TestUnkeyedPreviewDoesNotGenerateID(t *testing.T) {
	oldFlags, oldCfg, oldFormat := orderFlags, cfg, outputFormat
	defer func() { orderFlags, cfg, outputFormat = oldFlags, oldCfg, oldFormat }()
	cfg = nil
	outputFormat = formatJSON
	orderFlags.account, orderFlags.exchange = "account-1", "US"
	orderFlags.clientRequestID, orderFlags.execute = "", ""
	var runErr error
	var preview string
	stderr := captureOrderStderr(t, func() {
		preview = captureStdout(t, func() { runErr = runCancelOrder(orderCancelCmd, []string{"order-1"}) })
	})
	if runErr != nil || strings.Contains(stderr, "Client request ID:") || strings.Contains(preview, "client_request_id") {
		t.Fatalf("preview=%q stderr=%q err=%v", preview, stderr, runErr)
	}
}

var _ io.Writer = failingRequestIDWriter{}

func TestManualRetryReusesPreviouslyGeneratedKey(t *testing.T) {
	oldFlags, oldCfg, oldService, oldFormat := orderFlags, cfg, tradeSvc, outputFormat
	defer func() { orderFlags, cfg, tradeSvc, outputFormat = oldFlags, oldCfg, oldService, oldFormat }()
	var requests []string
	server := manualRetryServer(t, &requests)
	defer server.Close()
	cfg = nil
	tradeSvc = service.NewTradeService(client.New(server.URL))
	outputFormat = formatJSON
	orderFlags.account, orderFlags.exchange = "account-1", "US"
	orderFlags.clientRequestID = ""
	orderFlags.execute = dryrun.OnOrder("cancel", "order-1").Code()
	var runErr error
	stderr := captureOrderStderr(t, func() { captureStdout(t, func() { runErr = runCancelOrder(orderCancelCmd, []string{"order-1"}) }) })
	key := strings.TrimPrefix(strings.SplitN(stderr, "\n", 2)[0], "Client request ID: ")
	if runErr == nil || !orderUUIDPattern.MatchString(key) || !strings.Contains(stderr, "Retry after 0 seconds") {
		t.Fatalf("key=%q stderr=%q err=%v", key, stderr, runErr)
	}
	orderFlags.clientRequestID = key
	stderr = captureOrderStderr(t, func() { captureStdout(t, func() { runErr = runCancelOrder(orderCancelCmd, []string{"order-1"}) }) })
	if runErr != nil || len(requests) != 2 || requests[0] != requests[1] || !strings.Contains(stderr, "replayed: true") {
		t.Fatalf("requests=%v stderr=%q err=%v", requests, stderr, runErr)
	}
}

func manualRetryServer(t *testing.T, requests *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		*requests = append(*requests, string(data))
		if len(*requests) == 1 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "processing", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("X-Idempotent-Replayed", "true")
		fmt.Fprint(w, `{"s":"ok"}`)
	}))
}
