package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/futunn/futu/internal/client"
)

func TestPlaceOrderMissingOrderIDIsUncertain(t *testing.T) {
	cases := map[string]string{
		"no data":    `{"s":"ok"}`,
		"null data":  `{"s":"ok","d":null}`,
		"missing ID": `{"s":"ok","d":{}}`,
		"empty ID":   `{"s":"ok","d":{"order_id":""}}`,
		"blank ID":   `{"s":"ok","d":{"order_id":"  "}}`,
	}
	for name, response := range cases {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				fmt.Fprint(w, response)
			}))
			defer server.Close()
			svc := NewTradeService(client.New(server.URL))
			order, err := svc.PlaceOrder(context.Background(), PlaceOrderRequest{
				Account: "123", Code: "US.AAPL", Side: "BUY", OrderType: "MARKET", Qty: 1,
				TimeInForce: "DAY", ClientRequestID: "request-key_1234567890",
			})
			if !errors.Is(err, ErrOrderPlacementUncertain) || !strings.Contains(err.Error(), "may not have been placed") || !strings.Contains(err.Error(), "check") {
				t.Fatalf("expected uncertain result with check-before-retry guidance; order=%#v err=%v", order, err)
			}
			if order != nil || calls != 1 {
				t.Fatalf("order=%#v requests=%d", order, calls)
			}
		})
	}
}
