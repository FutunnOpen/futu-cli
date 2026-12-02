package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/futunn/futu/internal/client"
	"github.com/futunn/futu/internal/service"
)

func TestPlaceOrderConfirmedWithoutOrderIDIsUncertain(t *testing.T) {
	oldService, oldStdin, oldFormat := tradeSvc, os.Stdin, outputFormat
	defer func() { tradeSvc, os.Stdin, outputFormat = oldService, oldStdin, oldFormat }()
	server := missingConfirmationOrderIDServer(t)
	defer server.Close()
	tradeSvc = service.NewTradeService(client.New(server.URL))
	outputFormat = formatJSON
	input, err := os.CreateTemp(t.TempDir(), "confirm")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if _, err := input.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := input.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	os.Stdin = input
	var submitErr error
	output := captureStdout(t, func() {
		captureOrderStderr(t, func() {
			submitErr = submitOrder(orderBuyCmd, service.PlaceOrderRequest{
				Account: "123", Code: "US.AAPL", Side: "BUY", OrderType: "MARKET", Qty: 1, TimeInForce: "DAY",
			})
		})
	})
	if submitErr == nil || !strings.Contains(submitErr.Error(), "may not have been placed") || !strings.Contains(submitErr.Error(), "check") {
		t.Fatalf("expected uncertain result, got %v", submitErr)
	}
	if len(strings.TrimSpace(output)) > 0 {
		t.Fatalf("unexpected success output: %s", output)
	}
}

func missingConfirmationOrderIDServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1.0/accounts/123/orders":
			fmt.Fprint(w, `{"s":"error","need_order_confirm":true,"confirm_id":"confirm-1"}`)
		case "/api/v1.0/accounts/123/order_confirm":
			fmt.Fprint(w, `{"s":"ok","d":{}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
}

func TestPlaceOrderWithoutOrderIDDoesNotReportSuccess(t *testing.T) {
	oldService, oldFormat := tradeSvc, outputFormat
	defer func() { tradeSvc, outputFormat = oldService, oldFormat }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"s":"ok","d":{}}`)
	}))
	defer server.Close()
	tradeSvc = service.NewTradeService(client.New(server.URL))
	outputFormat = formatJSON
	var submitErr error
	output := captureStdout(t, func() {
		submitErr = submitOrder(orderBuyCmd, service.PlaceOrderRequest{
			Account: "123", Code: "US.AAPL", Side: "BUY", OrderType: "MARKET", Qty: 1, TimeInForce: "DAY",
		})
	})
	if !errors.Is(submitErr, service.ErrOrderPlacementUncertain) || len(strings.TrimSpace(output)) > 0 {
		t.Fatalf("expected uncertain result without success output; output=%q err=%v", output, submitErr)
	}
}
