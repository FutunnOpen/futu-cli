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
		{"defaults", "BTCUSD", "LIMIT", "USD", "BTC", []string{"--price", "65000"}},
		{"explicit currency and type", "ETHHKD", "MARKET", "HKD", "ETH", []string{"--type", "market", "--currency", "hkd"}},
		{"explicit coin", "BTCUSD", "LIMIT", "USD", "ETH", []string{"--coin", "eth", "--price", "65000"}},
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

func TestCryptoMaxQtyRejectsInvalidLimitPrice(t *testing.T) {
	for _, price := range []string{"", "0", "-1", "NaN"} {
		cmd := cryptoDefaultTestCommands(t)["max-qty"]
		if err := cmd.Flags().Parse([]string{"--account", "test-account", "--price", price}); err != nil {
			t.Fatal(err)
		}
		if _, err := buildCryptoMaxQtyRequest("BTCUSD"); err == nil {
			t.Errorf("limit purchasing power accepted %q", price)
		}
	}
}

func TestCryptoPageSizeBoundaries(t *testing.T) {
	for size, valid := range map[int]bool{0: false, 1: true, 50: true, 51: false} {
		if got := validateCryptoPageSize(size) == nil; got != valid {
			t.Errorf("page size %d: valid=%t, want %t", size, got, valid)
		}
	}
}

func TestCryptoPlaceOrderRejectsInvalidFlagCombinations(t *testing.T) {
	for name, flags := range map[string][]string{
		"both units":     {"--side", "BUY", "--qty", "1", "--cash-qty", "100"},
		"cash sell":      {"--side", "SELL", "--cash-qty", "100"},
		"missing expiry": {"--side", "BUY", "--qty", "1", "--time-in-force", "TIF_GTD"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := cryptoDefaultTestCommands(t)["place"]
			args := append([]string{"--account", "test-account", "--req-id", "test-request"}, flags...)
			if err := cmd.Flags().Parse(args); err != nil {
				t.Fatal(err)
			}
			if _, err := buildCryptoPlaceOrderRequest("BTCUSD", ""); err == nil {
				t.Fatal("invalid flag combination was accepted")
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
