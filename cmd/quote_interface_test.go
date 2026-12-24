package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/futunn/futu/internal/client"
	"github.com/futunn/futu/internal/service"
	"github.com/spf13/cobra"
)

func TestHistoryKLineLegacyTimeCursor(t *testing.T) {
	const cursor = "1796792399000"
	for _, response := range []string{
		`{"data":{"kline_list":[{}]},"pagination":{"has_more":true},"next_time":` + cursor + `}`,
		`{"data":{"kline_list":[{}]},"extra":{"next_time":` + cursor + `}}`,
	} {
		t.Run(response, func(t *testing.T) {
			previous := historyKLineFlags
			t.Cleanup(func() { historyKLineFlags = previous })
			historyKLineFlags.end, historyKLineFlags.nextTime = "2026-12-10", 1796792399000
			useQuoteInterfaceFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if q := r.URL.Query(); q.Get("next_time") != cursor || q.Has("end") {
					t.Errorf("unexpected query %v", q)
				}
				fmt.Fprint(w, response)
			})
			output := captureStdout(t, func() {
				if err := runHistoryKLine(&cobra.Command{}, []string{"US.AAPL"}); err != nil {
					t.Fatal(err)
				}
			})
			var data map[string]json.RawMessage
			if err := json.Unmarshal([]byte(output), &data); err != nil {
				t.Fatal(err)
			}
			if nested := data["data"]; len(nested) > 0 {
				data = nil
				if err := json.Unmarshal(nested, &data); err != nil {
					t.Fatal(err)
				}
			}
			if got := string(data["next_time"]); got != cursor {
				t.Fatalf("cursor = %q, want %q; output=%s", got, cursor, output)
			}
		})
	}
}

func TestQuoteRESTRequiredParameters(t *testing.T) {
	useQuoteInterfaceFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("missing required input reached %s", r.URL)
		http.Error(w, "unexpected call", http.StatusBadRequest)
	})
	for id, flag := range map[string]string{
		"news.by_source": "source-id", "news.by_security": "symbol",
		"quote.event_contract_contracts": "event", "quote.etf_screen": "market",
	} {
		cmd := quoteInterfaceCommand(t, id)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--"+flag+" is required") {
			t.Errorf("%s: got %v, want required --%s", id, err, flag)
		}
	}
}

func TestQuoteRESTKeepsSearchKeywordAndExplicitZero(t *testing.T) {
	useQuoteInterfaceFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v1.0/news/by-source":
			if q.Get("source_id") != "0" || q.Get("page_size") != "20" {
				t.Errorf("unexpected lookup query %v", q)
			}
		case "/api/v1.0/news/search":
			if q.Get("keyword") != "TODAY" || q.Has("symbol") || q.Get("page_size") != "10" {
				t.Errorf("unexpected search query %v", q)
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"data":{"items":[]}}`)
	})
	for id, args := range map[string][]string{
		"news.by_source":   {"--source-id", "0"},
		newsSearchEndpoint: {"--keyword", "TODAY"},
	} {
		cmd := quoteInterfaceCommand(t, id)
		cmd.SetArgs(args)
		captureStdout(t, func() {
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func useQuoteInterfaceFixture(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	previousSvc, previousFormat := quoteSvc, outputFormat
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Cleanup(func() { quoteSvc, outputFormat = previousSvc, previousFormat })
	quoteSvc, outputFormat = service.NewQuoteService(client.New(server.URL)), formatJSON
}

func quoteInterfaceCommand(t *testing.T, id string) *cobra.Command {
	t.Helper()
	for _, spec := range loadQuoteRESTSpecs() {
		if spec.ID == id {
			return newQuoteRESTCommand(&spec)
		}
	}
	t.Fatalf("missing quote spec %s", id)
	return nil
}
