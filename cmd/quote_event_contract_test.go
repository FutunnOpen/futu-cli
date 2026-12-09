package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/futunn/futu/internal/client"
	"github.com/futunn/futu/internal/quotepush"
	"github.com/futunn/futu/internal/service"
	"github.com/spf13/cobra"
)

const (
	testEventContract = "KS.KXNFLGAME-26DEC07DALSEA-SEA"
	testOtherSymbol   = "US.AAPL"
	testQuoteResponse = `{"ret_code":0,"data":{"quote_list":[{"code":"KS.KXNFLGAME-26DEC07DALSEA-SEA","last_price":0.42}],"snapshot_list":[{"code":"KS.KXNFLGAME-26DEC07DALSEA-SEA"}]}}`
)

type eventQuoteCase struct {
	name, path, bodyField string
	command               *cobra.Command
	run                   func(*cobra.Command, []string) error
}

func TestEventContractQuoteCommands(t *testing.T) {
	cases := []eventQuoteCase{
		{"quote", "/api/v1.0/quote/stock-quote", "code_list", quoteCmd, runQuote},
		{"snapshot", "/api/v1.0/quote/snapshot", "code_list", snapshotCmd, runSnapshot},
		{"basicinfo", "/api/v1.0/quote/stock-basicinfo", "code_list", basicInfoCmd, runBasicInfo},
		{"order-book", "/api/v1.0/quote/order-book", "code", orderBookCmd, runOrderBook},
		{"kline", "/api/v1.0/quote/" + testEventContract + "/cur-kline", "", klineCmd, runKLine},
		{"history-kline", "/api/v1.0/quote/" + testEventContract + "/history-kline", "", historyKLineCmd, runHistoryKLine},
		{"ticker", "/api/v1.0/quote/" + testEventContract + "/rt-ticker", "", tickerCmd, runTicker},
		{"rt-data", "/api/v1.0/quote/" + testEventContract + "/rt-data", "", rtDataCmd, runRTData},
		{"option-chain", "/api/v1.0/quote/" + testEventContract + "/option-chain", "", chainCmd, runOptionChain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { exerciseEventQuote(t, tc) })
	}
}

func exerciseEventQuote(t *testing.T, tc eventQuoteCase) {
	t.Helper()
	if tc.name == "option-chain" {
		previous := optionChainFlags
		optionChainFlags.start = "2026-01-01"
		optionChainFlags.end = "2026-01-31"
		t.Cleanup(func() { optionChainFlags = previous })
	}
	requests := 0
	useEventQuoteServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		checkEventQuoteRequest(t, r, tc)
		fmt.Fprint(w, testQuoteResponse)
	})
	args := []string{testEventContract}
	if tc.bodyField == "code_list" {
		args = append(args, testOtherSymbol)
	}
	var err error
	output := captureStdout(t, func() { err = tc.run(tc.command, args) })
	if err != nil || requests != 1 {
		t.Fatalf("%s: error = %v, requests = %d", tc.name, err, requests)
	}
	if (tc.name == "quote" || tc.name == "snapshot") && !strings.Contains(output, testEventContract) {
		t.Fatalf("%s output did not contain the event contract: %q", tc.name, output)
	}
}

func checkEventQuoteRequest(t *testing.T, r *http.Request, tc eventQuoteCase) {
	t.Helper()
	method := http.MethodGet
	if len(tc.bodyField) > 0 {
		method = http.MethodPost
	}
	if r.Method != method || r.URL.Path != tc.path {
		t.Errorf("request = %s %s; want %s %s", r.Method, r.URL.Path, method, tc.path)
	}
	if len(tc.bodyField) == 0 {
		return
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Errorf("decode request: %v", err)
		return
	}
	checkEventRequestBody(t, body, tc.bodyField)
}

func checkEventRequestBody(t *testing.T, body map[string]json.RawMessage, field string) {
	t.Helper()
	if field == "code" {
		var code string
		if err := json.Unmarshal(body[field], &code); err != nil || code != testEventContract {
			t.Errorf("code = %q, error = %v", code, err)
		}
		return
	}
	var codes []string
	if err := json.Unmarshal(body[field], &codes); err != nil || !reflect.DeepEqual(codes, []string{testEventContract, testOtherSymbol}) {
		t.Errorf("code_list = %v, error = %v", codes, err)
	}
}

func useEventQuoteServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	previous := quoteSvc
	quoteSvc = service.NewQuoteService(client.New(server.URL, client.WithToken("test")))
	t.Cleanup(func() {
		quoteSvc = previous
		server.Close()
	})
}

func TestEventContractServiceErrorIsPreserved(t *testing.T) {
	useEventQuoteServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ret_code":123,"ret_msg":"contract not found"}`)
	})
	err := runQuote(quoteCmd, []string{testEventContract})
	if err == nil || !strings.Contains(err.Error(), "contract not found") {
		t.Fatalf("service error = %v", err)
	}
}

func TestEventContractNoQuoteData(t *testing.T) {
	useEventQuoteServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ret_code":0,"data":{"quote_list":[]}}`)
	})
	var err error
	output := captureStdout(t, func() { err = runQuote(quoteCmd, []string{testEventContract}) })
	if err != nil || strings.Contains(output, testEventContract) {
		t.Fatalf("empty quote: error = %v, output = %q", err, output)
	}
}

func TestEventContractServiceUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	previous := quoteSvc
	quoteSvc = service.NewQuoteService(client.New(server.URL))
	t.Cleanup(func() { quoteSvc = previous })
	err := runQuote(quoteCmd, []string{testEventContract})
	if err == nil || strings.Contains(err.Error(), "parsing symbol") {
		t.Fatalf("unavailable service error = %v", err)
	}
}

func TestEventContractRESTSymbolFlag(t *testing.T) {
	testQuoteCodeQueryParameter(t, "news.by_security", testEventContract, nil)
}

func TestEventContractTradingSymbolParsing(t *testing.T) {
	tests := []struct {
		name  string
		parse func(string) (string, error)
	}{
		{"order", func(input string) (string, error) { return parsePlaceOrderSymbol(input, "") }},
		{"simulated order", parseSimSymbol},
		{"trading filter", parseOptionalFutuCode},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, err := tt.parse(testEventContract)
			if err != nil || code != testEventContract {
				t.Fatalf("code = %q, error = %v", code, err)
			}
		})
	}
}

func TestEventContractSubscriptionSymbols(t *testing.T) {
	codes, err := parseFutuCodes([]string{testEventContract, testOtherSymbol})
	if err != nil {
		t.Fatal(err)
	}
	subscription, err := quotepush.NormalizeSubscribe(codes, []string{"quote"}, "", "")
	if err != nil || !reflect.DeepEqual(subscription.Symbols, []string{testEventContract, testOtherSymbol}) {
		t.Fatalf("subscription = %+v, error = %v", subscription, err)
	}
}
