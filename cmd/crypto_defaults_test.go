package cmd

import (
	"testing"

	"github.com/spf13/cobra"
)

func cryptoDefaultTestCommands(t *testing.T) map[string]*cobra.Command {
	t.Helper()
	previous := cryptoOrderFlags
	t.Cleanup(func() { cryptoOrderFlags = previous })
	commands := map[string]*cobra.Command{
		"max-qty": {}, "place": {}, "buy": {}, "sell": {}, "history": {},
	}
	registerCryptoMaxQtyFlags(commands["max-qty"])
	registerCryptoOrderFlags(commands["place"], true)
	registerCryptoOrderFlags(commands["buy"], false)
	registerCryptoOrderFlags(commands["sell"], false)
	registerCryptoHistoryOrderFlags(commands["history"])
	return commands
}

func TestCryptoMaxQtyRequestDefaults(t *testing.T) {
	tests := []struct {
		name, symbol, orderType, currency, coin string
		flags                                   []string
	}{
		{"defaults", "BTCUSD", "LIMIT", "USD", "BTC", nil},
		{"explicit currency and type", "ETHHKD", "MARKET", "HKD", "ETH", []string{"--type", "market", "--currency", "hkd"}},
		{"explicit coin", "BTCUSD", "LIMIT", "USD", "ETH", []string{"--coin", "eth"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			commands := cryptoDefaultTestCommands(t)
			flags := append([]string{"--account", "test-account"}, test.flags...)
			if err := commands["max-qty"].Flags().Parse(flags); err != nil {
				t.Fatal(err)
			}
			request, err := buildCryptoMaxQtyRequest(test.symbol)
			if err != nil {
				t.Fatal(err)
			}
			if request.OrderType != test.orderType || request.Currency != test.currency || request.Coin != test.coin {
				t.Fatalf("got type=%q currency=%q coin=%q; want type=%q currency=%q coin=%q", request.OrderType, request.Currency, request.Coin, test.orderType, test.currency, test.coin)
			}
		})
	}
}

func TestCryptoPlaceOrderRequestDefaults(t *testing.T) {
	tests := []struct {
		name, command, fixedSide, side, orderType string
		flags                                     []string
	}{
		{"place", "place", "", "BUY", "LIMIT", []string{"--side", "buy"}},
		{"buy", "buy", "BUY", "BUY", "LIMIT", nil},
		{"sell", "sell", "SELL", "SELL", "LIMIT", nil},
		{"explicit type", "buy", "BUY", "BUY", "MARKET", []string{"--type", "market"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			commands := cryptoDefaultTestCommands(t)
			flags := append([]string{"--account", "test-account", "--req-id", "test-request"}, test.flags...)
			if err := commands[test.command].Flags().Parse(flags); err != nil {
				t.Fatal(err)
			}
			request, err := buildCryptoPlaceOrderRequest("BTCUSD", test.fixedSide)
			if err != nil {
				t.Fatal(err)
			}
			if request.Side != test.side || request.OrderType != test.orderType {
				t.Fatalf("got side=%q type=%q; want side=%q type=%q", request.Side, request.OrderType, test.side, test.orderType)
			}
		})
	}
}

func TestCryptoHistoryOrderRequestFilters(t *testing.T) {
	tests := []struct {
		name, currency, side, orderType string
		flags                           []string
	}{
		{"unfiltered", "", "", "", nil},
		{"explicit filters", "USD", "BUY", "LIMIT", []string{"--currency", "usd", "--side", "buy", "--type", "limit"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			commands := cryptoDefaultTestCommands(t)
			flags := append([]string{"--account", "test-account"}, test.flags...)
			if err := commands["history"].Flags().Parse(flags); err != nil {
				t.Fatal(err)
			}
			request, err := buildCryptoHistoryOrdersRequest()
			if err != nil {
				t.Fatal(err)
			}
			if request.Currency != test.currency || request.Side != test.side || request.OrderType != test.orderType {
				t.Fatalf("got currency=%q side=%q type=%q; want currency=%q side=%q type=%q", request.Currency, request.Side, request.OrderType, test.currency, test.side, test.orderType)
			}
		})
	}
}
