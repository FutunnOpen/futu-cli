package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/futunn/futu/internal/client"
)

const testClientRequestID = "request-key_1234567890"

func TestClientRequestIDValidation(t *testing.T) {
	cases := []struct {
		name, id string
		valid    bool
	}{
		{"omitted", "", true}, {"minimum", strings.Repeat("a", 16), true},
		{"maximum", strings.Repeat("Z", 64), true}, {"allowed", "abc123ABC_-valid", true},
		{"too short", strings.Repeat("a", 15), false}, {"too long", strings.Repeat("a", 65), false},
		{"whitespace", "valid-request id-123", false}, {"punctuation", "valid.request-id-123", false},
		{"unicode", "valid-request-你好-123", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateClientRequestID(tc.id)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}

type orderAction func(*TradeService, string, *http.Header) error

func orderActions() map[string]orderAction {
	return map[string]orderAction{
		http.MethodPost: func(s *TradeService, id string, h *http.Header) error {
			_, err := s.PlaceOrder(context.Background(), PlaceOrderRequest{Account: "123", Code: "US.AAPL", Side: "BUY", OrderType: "MARKET", Qty: 1, TimeInForce: "DAY", ClientRequestID: id, ResponseHeaders: h})
			return err
		},
		http.MethodPut: func(s *TradeService, id string, h *http.Header) error {
			_, err := s.ModifyOrder(context.Background(), "order-1", ModifyOrderRequest{Account: "123", Exchange: "US", Qty: 1, ClientRequestID: id, ResponseHeaders: h})
			return err
		},
		http.MethodDelete: func(s *TradeService, id string, h *http.Header) error {
			return s.CancelOrder(context.Background(), "order-1", CancelOrderRequest{Account: "123", Exchange: "US", ClientRequestID: id, ResponseHeaders: h})
		},
	}
}

func TestOrderIdempotencyPayloadAndRetries(t *testing.T) {
	for method, action := range orderActions() {
		for _, keyed := range []bool{true, false} {
			name := method + "/unkeyed"
			if keyed {
				name = method + "/keyed"
			}
			t.Run(name, func(t *testing.T) { testOrderRetry(t, method, action, keyed) })
		}
	}
}

func testOrderRetry(t *testing.T, method string, action orderAction, keyed bool) {
	t.Helper()
	calls := 0
	server := newOrderRetryServer(t, method, keyed, &calls)
	defer server.Close()
	s := NewTradeService(client.New(server.URL))
	id := ""
	if keyed {
		id = testClientRequestID
	}
	var headers http.Header
	err := action(s, id, &headers)
	if keyed {
		if err != nil || calls != 2 || headers.Get("X-Idempotent-Replayed") != "true" {
			t.Fatalf("keyed: calls=%d headers=%v err=%v", calls, headers, err)
		}
	} else if err == nil || calls != 1 {
		t.Fatalf("unkeyed: calls=%d err=%v", calls, err)
	}
}

func newOrderRetryServer(t *testing.T, method string, keyed bool, calls *int) *httptest.Server {
	t.Helper()
	var firstBody string
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.Method != method {
			t.Errorf("method = %s", r.Method)
		}
		if method == http.MethodDelete && r.URL.Query().Get("exchange") != "US" {
			t.Error("missing exchange query")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if *calls == 1 {
			firstBody = string(data)
		} else if firstBody != string(data) {
			t.Error("retry body changed")
		}
		checkOrderRequestBody(t, data, method, keyed)
		if *calls == 1 {
			http.Error(w, `{"message":"temporary error"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Idempotent-Replayed", "true")
		fmt.Fprint(w, `{"s":"ok","d":{"order_id":"order-1"}}`)
	}))
}

func checkOrderRequestBody(t *testing.T, body []byte, method string, keyed bool) {
	t.Helper()
	if method == http.MethodDelete && !keyed {
		if len(body) != 0 {
			t.Errorf("unexpected cancel body %q", body)
		}
		return
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Errorf("decode body: %v", err)
		return
	}
	value, present := fields["client_request_id"]
	if keyed && value != testClientRequestID {
		t.Errorf("key=%v", value)
	}
	if !keyed && present {
		t.Errorf("unexpected key=%v", value)
	}
	if method == http.MethodDelete && len(fields) != 1 {
		t.Errorf("cancel body=%v", fields)
	}
}

func TestOrderRetryAfterReturnedWithoutPrematureRetry(t *testing.T) {
	for method, action := range orderActions() {
		t.Run(method, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Retry-After", "7")
				http.Error(w, `{"message":"busy"}`, http.StatusServiceUnavailable)
			}))
			defer server.Close()
			var headers http.Header
			err := action(NewTradeService(client.New(server.URL)), testClientRequestID, &headers)
			if err == nil || calls != 1 || headers.Get("Retry-After") != "7" {
				t.Fatalf("calls=%d headers=%v err=%v", calls, headers, err)
			}
		})
	}
}

func TestInvalidOrderIdempotencyKeyDoesNotSendRequest(t *testing.T) {
	for method, action := range orderActions() {
		t.Run(method, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
			defer server.Close()
			err := action(NewTradeService(client.New(server.URL)), "bad", nil)
			if err == nil || calls != 0 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}
