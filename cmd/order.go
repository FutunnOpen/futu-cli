package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/futunn/futu/internal/dryrun"
	"github.com/futunn/futu/internal/output"
	"github.com/futunn/futu/internal/service"
	"github.com/futunn/futu/pkg/symbol"
)

// Order side constants.
const (
	orderSideBuy       = "BUY"
	orderSideSell      = "SELL"
	orderSideSellShort = "SELL_SHORT"
	orderSideBuyBack   = "BUY_BACK"
)

// Order type constants.
const (
	orderTypeLimit       = "LIMIT"
	orderTypeMarket      = "MARKET"
	orderTypeInputMarket = "market"
	defaultOrderType     = orderTypeInputMarket
	defaultTimeInForce   = "DAY"
	orderTypeModified    = "MODIFIED"
	orderClassMultiLeg   = "MLEG"
)

// Price format precision for order display.
const orderPriceFormat = "%.3f"

const (
	clientRequestIDFlagName  = "client-request-id"
	idempotentReplayedHeader = "X-Idempotent-Replayed"
	retryAfterHeader         = "Retry-After"
)

// Quantity argument position index.
const qtyArgIndex = 1

// Integer parsing base and bit size for quantity.
const (
	qtyParseBase    = 10
	qtyParseBitSize = 64
	maxOrderIDs     = 100
)

// Table header labels for the order list command.
const (
	orderHeaderID     = "OrderID"
	orderHeaderSymbol = "Symbol"
	orderHeaderSide   = "Side"
	orderHeaderType   = "Type"
	orderHeaderPrice  = "Price"
	orderHeaderQty    = "Qty"
	orderHeaderFilled = "Filled"
	orderHeaderStatus = "Status"
	orderHeaderTime   = "Time"
)

// Table header labels for the maximum quantity command.
const (
	tradingInfoHeaderKey             = "Key"
	tradingInfoHeaderValue           = "Value"
	tradingInfoLabelMaxCashBuy       = "Max Cash Buy"
	tradingInfoLabelMaxCashMarginBuy = "Max Cash + Margin Buy"
	tradingInfoLabelMaxPositionSell  = "Max Position Sell"
	tradingInfoLabelMaxSellShort     = "Max Sell Short"
	tradingInfoLabelMaxBuyBack       = "Max Buy Back"
	tradingInfoLabelLongRequiredIM   = "Long Required IM"
	tradingInfoLabelShortRequiredIM  = "Short Required IM"
)

// Table header labels for detailed order output.
const (
	orderDetailHeaderField = "Field"
	orderDetailHeaderValue = "Value"
)

var orderSideLabels = map[string]string{
	"BUY":        "Buy",
	"SELL":       "Sell",
	"SELL_SHORT": "Sell Short",
	"BUY_BACK":   "Buy Back",
}

var orderTypeLabels = map[string]string{
	"LIMIT":               "Limit",
	"MARKET":              "Market",
	"AUCTION":             "Auction Market",
	"AUCTION_LIMIT":       "Auction Limit",
	"STOP":                "Stop",
	"STOP_LIMIT":          "Stop Limit",
	"MARKET_IF_TOUCHED":   "Market If Touched",
	"LIMIT_IF_TOUCHED":    "Limit If Touched",
	"TRAILING_STOP":       "Trailing Stop",
	"TRAILING_STOP_LIMIT": "Trailing Stop Limit",
	"TWAP":                "TWAP",
	"TWAP_LIMIT":          "TWAP Limit",
	"VWAP":                "VWAP",
	"VWAP_LIMIT":          "VWAP Limit",
	"POV":                 "POV",
	"POV_LIMIT":           "POV Limit",
	"SLICER":              "Slicer",
	"SLICER_LIMIT":        "Slicer Limit",
	"PEG":                 "PEG",
	"PEG_LIMIT":           "PEG Limit",
	"ICEBERG_LIMIT":       "Iceberg Limit",
	orderTypeModified:     "Modified",
}

var orderStatusLabels = map[string]string{
	"WAITING_SUBMIT": "Waiting Submit",
	"SUBMITTING":     "Submitting",
	"SUBMITTED":      "Submitted",
	"FILLED_PART":    "Partially Filled",
	"FILLED_ALL":     "Filled",
	"CANCELLED_PART": "Partially Filled Then Cancelled",
	"CANCELLED_ALL":  "Cancelled",
	"FAILED":         "Failed",
	"DISABLED":       "Disabled",
	"DELETED":        "Deleted",
}

// orderFlags holds shared flag values for order subcommands.
var orderFlags struct {
	clientRequestID  string
	price            string
	auxPrice         string
	qty              string
	typ              string
	account          string
	exchange         string
	orderID          string
	market           string
	pageSize         int
	pageFlag         string
	start            int64
	end              int64
	symbol           string
	side             string
	timeInForce      string
	lotType          string
	remark           string
	session          string
	orderClass       string
	multiLegInfo     string
	execute          string
	subAccount       string
	positionID       string
	expireTime       int64
	trailType        string
	trailValue       string
	trailSpread      string
	positionOpenType string
	algoInfo         string
}

var orderCmd = &cobra.Command{
	Use:   "order",
	Short: "Order management",
	Long:  "Manage trading orders: buy, sell, cancel, and list orders.",
}

var orderBuyCmd = &cobra.Command{
	Use:   "buy <symbol> <qty>",
	Short: "Place a buy order",
	Long:  "Preview a buy order by default. Re-run with --execute <confirmation_code> to submit. Supports limit and market orders.",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runPlaceOrder(cmd, args, orderSideBuy)
	},
}

var orderSellCmd = &cobra.Command{
	Use:   "sell <symbol> <qty>",
	Short: "Place a sell order",
	Long:  "Preview a sell order by default. Re-run with --execute <confirmation_code> to submit. Supports limit and market orders.",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runPlaceOrder(cmd, args, orderSideSell)
	},
}

var orderPlaceCmd = &cobra.Command{
	Use:   "place <qty>",
	Short: "Place a generic securities order",
	Long:  "Preview a securities order by default. Re-run with --execute <confirmation_code> to submit. Supports sell-short, buy-back, conditional, and multi-leg orders. Non-multi-leg orders require --symbol.",
	Args:  cobra.ExactArgs(1),
	RunE:  runGenericPlaceOrder,
}

var orderCancelCmd = &cobra.Command{
	Use:   "cancel <order-id>",
	Short: "Cancel an order",
	Long:  "Preview cancellation by default. Re-run with --execute <confirmation_code> to cancel the specified open order.",
	Args:  cobra.ExactArgs(1),
	RunE:  runCancelOrder,
}

var orderModifyCmd = &cobra.Command{
	Use:   "modify <order-id>",
	Short: "Modify an order",
	Long:  "Preview an order modification by default. Re-run with --execute <confirmation_code> to modify quantity, price, or conditional trigger price.",
	Args:  cobra.ExactArgs(1),
	RunE:  runModifyOrder,
}

var orderListCmd = &cobra.Command{
	Use:   "list",
	Short: "List open orders",
	Long:  "List open orders for the current account, including orders filled or cancelled in the last 24 hours.",
	Args:  cobra.NoArgs,
	RunE:  runListOrders,
}

var orderHistoryCmd = &cobra.Command{
	Use:   "history",
	Short: "List historical orders",
	Long:  "List historical orders for the current account, with filters for market, time range, and symbol.",
	Args:  cobra.NoArgs,
	RunE:  runHistoryOrders,
}

var orderDetailCmd = &cobra.Command{
	Use:   "detail <order-id> [order-id...]",
	Short: "Show order details",
	Long:  "Get details for the specified order IDs. You can query up to 100 orders at once.",
	Args:  cobra.RangeArgs(1, maxOrderIDs),
	RunE:  runOrderDetails,
}

var orderMaxQtyCmd = &cobra.Command{
	Use:   "max-qty <symbol>",
	Short: "Query maximum tradable quantity",
	Long:  "Query maximum cash buy, margin buy, position sell, sell-short, and buy-back quantities for the specified symbol.",
	Args:  cobra.ExactArgs(1),
	RunE:  runMaxOrderQty,
}

var orderComboInfoCmd = &cobra.Command{
	Use:   "combo-info <qty>",
	Short: "Preview combo options buying power and margin",
	Long:  "Query available options buying power and margin preview for a combo order. Not supported for JP brokers. Pass the same multi-leg info, price, quantity, and side that will be used to place the order. Pass --order-id when previewing a modification.",
	Args:  cobra.ExactArgs(1),
	RunE:  runComboInfo,
}

var orderFeesCmd = &cobra.Command{
	Use:   "fees <order-id>",
	Short: "Query order fee breakdown",
	Long:  "Get fee details for a single order on the current or selected account. Canadian broker accounts and forex orders are not supported.",
	Args:  cobra.ExactArgs(1),
	RunE:  runOrderFees,
}

func init() {
	registerBuyFlags(orderBuyCmd)
	registerSellFlags(orderSellCmd)
	registerGenericPlaceFlags(orderPlaceCmd)
	registerModifyFlags(orderModifyCmd)
	registerCancelFlags(orderCancelCmd)
	registerListOrderFlags(orderListCmd)
	registerHistoryOrderFlags(orderHistoryCmd)
	registerDetailOrderFlags(orderDetailCmd)
	registerMaxQtyFlags(orderMaxQtyCmd)
	registerComboInfoFlags(orderComboInfoCmd)
	for _, command := range []*cobra.Command{orderBuyCmd, orderSellCmd, orderPlaceCmd, orderModifyCmd, orderCancelCmd} {
		registerClientRequestIDFlag(command)
	}
	registerExecuteFlag(orderBuyCmd, &orderFlags.execute)
	registerExecuteFlag(orderSellCmd, &orderFlags.execute)
	registerExecuteFlag(orderPlaceCmd, &orderFlags.execute)
	registerExecuteFlag(orderModifyCmd, &orderFlags.execute)
	registerExecuteFlag(orderCancelCmd, &orderFlags.execute)
	orderFeesCmd.Flags().StringP("account", "a", "", "Trading account ID")

	orderCmd.AddCommand(orderBuyCmd, orderSellCmd, orderPlaceCmd, orderModifyCmd, orderCancelCmd, orderListCmd, orderHistoryCmd, orderDetailCmd, orderMaxQtyCmd, orderComboInfoCmd, orderFeesCmd)
	rootCmd.AddCommand(orderCmd)
}

// registerBuyFlags adds --price, --type, and --account flags to a buy command.
func registerBuyFlags(cmd *cobra.Command) {
	registerPlaceFlags(cmd)
}

// registerSellFlags adds --price, --type, and --account flags to a sell command.
func registerSellFlags(cmd *cobra.Command) {
	registerPlaceFlags(cmd)
}

func registerGenericPlaceFlags(cmd *cobra.Command) {
	registerPlaceFlags(cmd)
	cmd.Flags().StringVar(&orderFlags.symbol, "symbol", "", "Symbol in MARKET.CODE format, for example US.AAPL (required for non-multi-leg orders)")
	cmd.Flags().StringVar(&orderFlags.side, "side", "", "Order side: BUY, SELL, SELL_SHORT, BUY_BACK (required; default: empty)")
	_ = cmd.MarkFlagRequired("side")
}

func registerClientRequestIDFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&orderFlags.clientRequestID, clientRequestIDFlagName, "", "Idempotency key: 16–64 ASCII letters, digits, - or _ (default: generated at submission)")
}

func registerPlaceFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&orderFlags.price, "price", "", "Order price string (default: empty; omit for market orders)")
	cmd.Flags().StringVarP(&orderFlags.typ, "type", "t", defaultOrderType, "Order type (default: market)")
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
	cmd.Flags().StringVar(&orderFlags.timeInForce, "time-in-force", defaultTimeInForce, "Time in force: DAY, GTC, GTD, IOC, FOK (default: DAY)")
	cmd.Flags().Int64Var(&orderFlags.expireTime, "expire-time", 0, "GTD expiry as a microsecond timestamp (required when time-in-force is GTD)")
	cmd.Flags().StringVar(&orderFlags.lotType, "lot-type", "", "HK or JP stock lot type: ROUND, ODD (default: empty, decided by backend)")
	cmd.Flags().StringVar(&orderFlags.remark, "remark", "", "Order remark, up to 64 bytes (default: empty)")
	cmd.Flags().StringVar(&orderFlags.session, "session", "", "Trading session: RTH, RTH+Pre/Post-Mkt, Post-Mkt, OVERNIGHT, ALL_DAY (default: empty, decided by backend)")
	cmd.Flags().StringVar(&orderFlags.auxPrice, "aux-price", "", "Conditional trigger price string (default: empty)")
	cmd.Flags().StringVar(&orderFlags.orderClass, "order-class", "", "Order class: MLEG (default: empty for normal orders)")
	cmd.Flags().StringVar(&orderFlags.multiLegInfo, "multi-leg-info", "", "Multi-leg order JSON object (default: empty)")
	cmd.Flags().StringVar(&orderFlags.subAccount, "sub-acc-id", "", "JP sub_acc_id from the account's tradable sub_accounts (default: the only sub_acc_id when the account has one)")
	cmd.Flags().StringVar(&orderFlags.positionID, "position-id", "", "Position ID to close. Required for forex SELL and BUY_BACK; optional otherwise")
	cmd.Flags().StringVar(&orderFlags.trailType, "trail-type", "", "Trailing type: RATIO, AMOUNT (required for trailing stop orders)")
	cmd.Flags().StringVar(&orderFlags.trailValue, "trail-value", "", "Trailing amount or ratio. For RATIO, 0.5 means 0.5%")
	cmd.Flags().StringVar(&orderFlags.trailSpread, "trail-spread", "", "Trailing spread (required for TRAILING_STOP_LIMIT)")
	cmd.Flags().StringVar(&orderFlags.positionOpenType, "position-open-type", "", "Trailing stop open type: DISABLE_POSITION_OPEN, ENABLE_POSITION_OPEN")
	cmd.Flags().StringVar(&orderFlags.algoInfo, "algo-info", "", "Algo order JSON object (required for algo order types)")
}

// registerListOrderFlags adds flags for the list orders command.
func registerListOrderFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
	cmd.Flags().StringVarP(&orderFlags.market, "market", "m", service.DefaultTradingMarket, "Trading market: HK, US, HKCC, SG, JP, AU, MY, KR (default: HK)")
	cmd.Flags().IntVar(&orderFlags.pageSize, "page-size", service.DefaultPageSize, "Page size, range 1-100 (default: 50)")
	cmd.Flags().StringVar(&orderFlags.pageFlag, "page-flag", "", "Initial pagination cursor (default: first page; remaining pages fetched automatically)")
}

// registerHistoryOrderFlags adds flags for the history orders command.
func registerHistoryOrderFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
	cmd.Flags().StringVarP(&orderFlags.market, "market", "m", service.DefaultTradingMarket, "Trading market: HK, US, HKCC, SG, JP, AU, MY, KR (default: HK)")
	cmd.Flags().Int64Var(&orderFlags.start, "start", 0, "Start time in microseconds (default: server chooses a 90-day window)")
	cmd.Flags().Int64Var(&orderFlags.end, "end", 0, "End time in microseconds (default: server chooses a 90-day window)")
	cmd.Flags().StringVar(&orderFlags.symbol, "symbol", "", "Symbol filter in MARKET.CODE format, for example US.AAPL")
	cmd.Flags().IntVar(&orderFlags.pageSize, "page-size", service.DefaultPageSize, "Page size, range 1-100 (default: 50)")
	cmd.Flags().StringVar(&orderFlags.pageFlag, "page-flag", "", "Initial pagination cursor (default: first page; remaining pages fetched automatically)")
}

// registerDetailOrderFlags adds flags for the detail order command.
func registerDetailOrderFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
	cmd.Flags().StringVar(&orderFlags.exchange, "exchange", "", "Exchange code (required, for example US or SEHK)")
	_ = cmd.MarkFlagRequired("exchange")
}

// registerModifyFlags adds flags required by the modify order command.
func registerModifyFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&orderFlags.qty, "qty", "", "New order quantity (required)")
	cmd.Flags().StringVar(&orderFlags.price, "price", "", "New order price string (required for limit orders; default: unchanged)")
	cmd.Flags().StringVar(&orderFlags.auxPrice, "aux-price", "", "New trigger price string for conditional orders (default: unchanged)")
	cmd.Flags().StringVar(&orderFlags.trailType, "trail-type", "", "New trailing type: RATIO, AMOUNT (trailing stop orders only)")
	cmd.Flags().StringVar(&orderFlags.trailValue, "trail-value", "", "New trailing amount or ratio (trailing stop orders only)")
	cmd.Flags().StringVar(&orderFlags.trailSpread, "trail-spread", "", "New trailing spread (TRAILING_STOP_LIMIT only)")
	cmd.Flags().StringVar(&orderFlags.algoInfo, "algo-info", "", "New algo order JSON object")
	cmd.Flags().StringVar(&orderFlags.exchange, "exchange", "", "Exchange code (required, for example HK or US)")
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
	_ = cmd.MarkFlagRequired("qty")
	_ = cmd.MarkFlagRequired("exchange")
}

// registerCancelFlags adds flags required by the cancel order command.
func registerCancelFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&orderFlags.exchange, "exchange", "", "Exchange code (required, for example HK or US)")
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
	_ = cmd.MarkFlagRequired("exchange")
}

func registerComboInfoFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&orderFlags.multiLegInfo, "multi-leg-info", "", "Multi-leg combo JSON object (required)")
	cmd.Flags().StringVar(&orderFlags.price, "price", "", "Order price string (required)")
	cmd.Flags().StringVar(&orderFlags.side, "side", "", "Order side: BUY, SELL, SELL_SHORT, BUY_BACK (required)")
	cmd.Flags().StringVar(&orderFlags.orderID, "order-id", "", "Existing combo order ID when previewing a modification (default: empty)")
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
	_ = cmd.MarkFlagRequired("multi-leg-info")
	_ = cmd.MarkFlagRequired("price")
	_ = cmd.MarkFlagRequired("side")
}

// registerMaxQtyFlags adds flags for the max-qty command.
func registerMaxQtyFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&orderFlags.price, "price", "", "Reference price string (required for non-market orders; default: empty)")
	cmd.Flags().StringVar(&orderFlags.subAccount, "sub-acc-id", "", "JP sub_acc_id from the account's tradable sub_accounts (default: the only sub_acc_id when the account has one)")
	cmd.Flags().StringVar(&orderFlags.positionID, "position-id", "", "Position ID. When set, max sell and buy-back are calculated for this position")
	cmd.Flags().StringVar(&orderFlags.session, "session", "", "Trading session: RTH, RTH+Pre/Post-Mkt, Post-Mkt, OVERNIGHT, ALL_DAY (default: empty)")
	cmd.Flags().StringVarP(&orderFlags.typ, "type", "t", defaultOrderType, "Order type: limit, market (default: market)")
	cmd.Flags().StringVar(&orderFlags.orderID, "order-id", "", "Original order ID for order modification scenarios (default: empty)")
	cmd.Flags().StringVarP(&orderFlags.account, "account", "a", "", "Trading account ID (default: config default_account)")
}

// runPlaceOrder is the shared handler for buy and sell subcommands.
func runPlaceOrder(cmd *cobra.Command, args []string, side string) error {
	req, err := buildPlaceOrderRequest(args[0], args[qtyArgIndex], side)
	if err != nil {
		return err
	}
	if err := applyResolvedSubAccount(cmd, &req); err != nil {
		return err
	}
	proceed, err := gateTradeExecution(
		dryrun.Order(req.Side, req.Code, orderQuantity(req.QtyText, req.Qty), req.Price),
		orderFlags.execute,
		placeOrderPreview(req),
	)
	if err != nil || !proceed {
		return err
	}
	return submitOrder(cmd, req)
}

// runGenericPlaceOrder handles the place subcommand.
func runGenericPlaceOrder(cmd *cobra.Command, args []string) error {
	req, err := buildPlaceOrderRequest(orderFlags.symbol, args[0], orderFlags.side)
	if err != nil {
		return err
	}
	if err := applyResolvedSubAccount(cmd, &req); err != nil {
		return err
	}
	proceed, err := gateTradeExecution(
		dryrun.Order(req.Side, req.Code, orderQuantity(req.QtyText, req.Qty), req.Price),
		orderFlags.execute,
		placeOrderPreview(req),
	)
	if err != nil || !proceed {
		return err
	}
	return submitOrder(cmd, req)
}

func addClientRequestIDPreview(preview map[string]any, id string) {
	if len(id) > 0 {
		preview["client_request_id"] = id
	}
}

func reportOrderIdempotency(headers http.Header, requestErr error, requestID string) {
	replayed := headers.Get(idempotentReplayedHeader)
	if replayed == "true" || replayed == "false" {
		fmt.Fprintf(os.Stderr, "Idempotent response replayed: %s\n", replayed)
	}
	if requestErr != nil && len(requestID) > 0 {
		if seconds, err := strconv.Atoi(headers.Get(retryAfterHeader)); err == nil && seconds >= 0 {
			fmt.Fprintf(os.Stderr, "Retry after %d seconds with the same client request ID and request.\n", seconds)
		}
	}
}

func placeOrderPreview(req service.PlaceOrderRequest) map[string]any {
	preview := map[string]any{
		"side":        req.Side,
		"symbol":      req.Code,
		"qty":         orderQuantity(req.QtyText, req.Qty),
		"type":        req.OrderType,
		"price":       req.Price,
		"account":     req.Account,
		"sub_acc_id":  req.SubAccountID,
		"position_id": req.PositionID,
	}
	addClientRequestIDPreview(preview, req.ClientRequestID)
	if req.ExpireTime > 0 {
		preview["expire_time"] = req.ExpireTime
	}
	if req.TrailType != "" {
		preview["trail_type"] = req.TrailType
	}
	if req.TrailValue != "" {
		preview["trail_value"] = req.TrailValue
	}
	if req.TrailSpread != "" {
		preview["trail_spread"] = req.TrailSpread
	}
	if req.PositionOpenType != "" {
		preview["position_open_type"] = req.PositionOpenType
	}
	if len(req.AlgoInfo) > 0 {
		preview["algo_info"] = json.RawMessage(req.AlgoInfo)
	}
	return preview
}

func applyResolvedSubAccount(cmd *cobra.Command, req *service.PlaceOrderRequest) error {
	subAccountID, err := resolveSubAccountID(cmdContext(cmd), req.Account, orderFlags.subAccount)
	if err != nil {
		return err
	}
	req.SubAccountID = subAccountID
	return nil
}

func buildPlaceOrderRequest(rawSymbol, rawQty, side string) (service.PlaceOrderRequest, error) {
	qty, account, err := parseOrderQuantityAndAccount(rawQty)
	if err != nil {
		return service.PlaceOrderRequest{}, err
	}
	if err := service.ValidateClientRequestID(orderFlags.clientRequestID); err != nil {
		return service.PlaceOrderRequest{}, err
	}
	req := service.PlaceOrderRequest{Account: account, Qty: qty, QtyText: strings.TrimSpace(rawQty), ClientRequestID: orderFlags.clientRequestID}
	if err := applyPlaceOrderFlags(&req, rawSymbol, side); err != nil {
		return service.PlaceOrderRequest{}, err
	}
	return req, nil
}

func orderQuantity(text string, fallback int64) string {
	if len(text) > 0 {
		return text
	}
	return formatQty(fallback)
}

func parseOrderQuantityAndAccount(rawQty string) (int64, string, error) {
	value, err := normalizeOptionalDecimal(rawQty, "quantity")
	if err != nil || len(value) == 0 {
		return 0, "", fmt.Errorf("quantity must be greater than 0")
	}
	parsed, _ := strconv.ParseFloat(value, qtyParseBitSize)
	qty := int64(parsed)
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return 0, "", fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	return qty, account, nil
}

func applyPlaceOrderFlags(req *service.PlaceOrderRequest, rawSymbol, side string) error {
	orderSide, err := normalizeOrderSide(side)
	if err != nil {
		return err
	}
	orderType, err := normalizeOrderType(orderFlags.typ)
	if err != nil {
		return err
	}
	code, err := parsePlaceOrderSymbol(rawSymbol, orderFlags.orderClass)
	if err != nil {
		return err
	}
	multiLegInfo, err := parseMultiLegInfo(orderFlags.multiLegInfo)
	if err != nil {
		return err
	}
	price, err := normalizePriceString(orderFlags.price)
	if err != nil {
		return fmt.Errorf("invalid price: %w", err)
	}
	auxPrice, err := normalizePriceString(orderFlags.auxPrice)
	if err != nil {
		return fmt.Errorf("invalid aux-price: %w", err)
	}
	req.Code, req.Side, req.OrderType = code, orderSide, orderType
	req.Price, req.AuxPrice = price, auxPrice
	req.LotType, req.Remark = strings.ToUpper(strings.TrimSpace(orderFlags.lotType)), orderFlags.remark
	req.OrderClass, req.MultiLegInfo = strings.ToUpper(strings.TrimSpace(orderFlags.orderClass)), multiLegInfo
	req.PositionID = strings.TrimSpace(orderFlags.positionID)
	return applyPlaceOrderExtras(req)
}

func applyPlaceOrderExtras(req *service.PlaceOrderRequest) error {
	timeInForce, err := normalizeTimeInForce(orderFlags.timeInForce)
	if err != nil {
		return err
	}
	session, err := normalizeTradingSession(orderFlags.session)
	if err != nil {
		return err
	}
	trailType, err := normalizeChoice(orderFlags.trailType, "trail type", "RATIO", "AMOUNT")
	if err != nil {
		return err
	}
	trailValue, err := normalizeOptionalDecimal(orderFlags.trailValue, "trail-value")
	if err != nil {
		return err
	}
	trailSpread, err := normalizeOptionalDecimal(orderFlags.trailSpread, "trail-spread")
	if err != nil {
		return err
	}
	openType, err := normalizeChoice(orderFlags.positionOpenType, "position open type", "DISABLE_POSITION_OPEN", "ENABLE_POSITION_OPEN")
	if err != nil {
		return err
	}
	algoInfo, err := parseOptionalJSONObject(orderFlags.algoInfo, "algo-info")
	if err != nil {
		return err
	}
	if orderFlags.expireTime < 0 {
		return fmt.Errorf("expire-time must be a microsecond timestamp")
	}
	if timeInForce == "GTD" && orderFlags.expireTime == 0 {
		return fmt.Errorf("expire-time is required when time-in-force is GTD")
	}
	req.TimeInForce = timeInForce
	req.Session = session
	req.ExpireTime = uint64(orderFlags.expireTime)
	req.TrailType = trailType
	req.TrailValue = trailValue
	req.TrailSpread = trailSpread
	req.PositionOpenType = openType
	req.AlgoInfo = algoInfo
	return nil
}

func normalizeTimeInForce(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		value = defaultTimeInForce
	}
	return normalizeChoice(value, "time in force", "DAY", "GTC", "GTD", "IOC", "FOK")
}

func normalizeTradingSession(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	switch value {
	case "RTH", "RTH+Pre/Post-Mkt", "Post-Mkt", "OVERNIGHT", "ALL_DAY":
		return value, nil
	default:
		return "", fmt.Errorf("unsupported trading session %q", value)
	}
}

func normalizeChoice(value, name string, allowed ...string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(value))
	if normalized == "" {
		return "", nil
	}
	for _, candidate := range allowed {
		if normalized == candidate {
			return normalized, nil
		}
	}
	return "", fmt.Errorf("unsupported %s %q", name, value)
}

func normalizeOptionalDecimal(value, name string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	parsed, err := strconv.ParseFloat(value, qtyParseBitSize)
	if err != nil || parsed <= 0 || math.IsInf(parsed, 0) || math.IsNaN(parsed) {
		return "", fmt.Errorf("invalid %s: must be a positive number", name)
	}
	return value, nil
}

func parseOptionalJSONObject(value, name string) (json.RawMessage, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	data := json.RawMessage(value)
	var object map[string]any
	if !json.Valid(data) || json.Unmarshal(data, &object) != nil || object == nil {
		return nil, fmt.Errorf("%s must be a JSON object", name)
	}
	return data, nil
}

func normalizePriceString(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) == 0 {
		return "", nil
	}
	parsed, err := strconv.ParseFloat(value, qtyParseBitSize)
	if err != nil || parsed <= 0 || math.IsInf(parsed, 0) || math.IsNaN(parsed) {
		return "", fmt.Errorf("must be a positive number")
	}
	return value, nil
}

func parsePlaceOrderSymbol(rawSymbol, orderClass string) (string, error) {
	if len(strings.TrimSpace(rawSymbol)) == 0 {
		if strings.EqualFold(strings.TrimSpace(orderClass), orderClassMultiLeg) {
			return "", nil
		}
		return "", fmt.Errorf("symbol is required for non-multi-leg orders")
	}
	sym, err := symbol.Parse(rawSymbol)
	if err != nil {
		return "", fmt.Errorf("parsing symbol: %w", err)
	}
	return sym.FutuCode(), nil
}

func parseMultiLegInfo(value string) (json.RawMessage, error) {
	value = strings.TrimSpace(value)
	if len(value) == 0 {
		return nil, nil
	}
	data := json.RawMessage(value)
	var object map[string]any
	if !json.Valid(data) || json.Unmarshal(data, &object) != nil || object == nil {
		return nil, fmt.Errorf("multi-leg-info must be a JSON object")
	}
	return data, nil
}

func normalizeOrderType(value string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(value))
	if _, ok := orderTypeLabels[normalized]; !ok || normalized == orderTypeModified {
		return "", fmt.Errorf("unsupported order type %q", value)
	}
	return normalized, nil
}

func normalizeOrderSide(value string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(value))
	switch normalized {
	case orderSideBuy, orderSideSell, orderSideSellShort, orderSideBuyBack:
		return normalized, nil
	default:
		return "", fmt.Errorf("unsupported order side %q", value)
	}
}

func confirmAction(prompt string) bool {
	fmt.Fprintf(os.Stderr, "%s (y/n): ", prompt)

	reader := bufio.NewReader(os.Stdin)
	input, err := reader.ReadString('\n')
	if err != nil {
		return false
	}

	answer := strings.TrimSpace(input)
	return len(answer) > 0 && (answer[0] == 'y' || answer[0] == 'Y')
}

// submitOrder calls the trade service to place the order and prints the result.
func submitOrder(cmd *cobra.Command, req service.PlaceOrderRequest) error {
	requestID, err := ensureClientRequestID(req.ClientRequestID)
	if err != nil {
		return err
	}
	req.ClientRequestID = requestID
	ctx := cmdContext(cmd)
	var headers http.Header
	req.ResponseHeaders = &headers
	order, err := tradeSvc.PlaceOrder(ctx, req)
	reportOrderIdempotency(headers, err, req.ClientRequestID)
	if err != nil {
		orderID, confirmErr := handleOrderConfirmation(ctx, err, "Confirm order with broker?")
		if confirmErr != nil {
			return fmt.Errorf("placing order: %w", confirmErr)
		}
		if err := service.ValidatePlacedOrderID(orderID); err != nil {
			return fmt.Errorf("placing order: %w", err)
		}
		order = &service.Order{
			OrderID: orderID,
			Symbol:  req.Code,
			Side:    req.Side,
			Type:    req.OrderType,
			Price:   parseDisplayPrice(req.Price),
			Qty:     req.Qty,
		}
		order.SetDisplayValues(req.Price, req.QtyText)
	}

	printResult(order, func() {
		renderSingleOrder(order)
	})
	return nil
}

// runModifyOrder handles the modify subcommand.
func runModifyOrder(cmd *cobra.Command, args []string) error {
	req, err := buildModifyOrderRequest()
	if err != nil {
		return err
	}
	proceed, err := gateTradeExecution(
		dryrun.Replace(args[0], orderQuantity(req.QtyText, req.Qty), req.Price),
		orderFlags.execute,
		modifyOrderPreview(args[0], req),
	)
	if err != nil || !proceed {
		return err
	}
	return submitModifyOrder(cmd, args[0], req)
}

func submitModifyOrder(cmd *cobra.Command, orderID string, req service.ModifyOrderRequest) error {
	requestID, err := ensureClientRequestID(req.ClientRequestID)
	if err != nil {
		return err
	}
	req.ClientRequestID = requestID
	ctx := cmdContext(cmd)
	var headers http.Header
	req.ResponseHeaders = &headers
	order, err := tradeSvc.ModifyOrder(ctx, orderID, req)
	reportOrderIdempotency(headers, err, req.ClientRequestID)
	if err != nil {
		if _, confirmErr := handleOrderConfirmation(ctx, err, "Confirm order modification with broker?"); confirmErr != nil {
			return fmt.Errorf("modifying order: %w", confirmErr)
		}
		order = &service.Order{
			OrderID: orderID,
			Type:    orderTypeModified,
			Price:   parseDisplayPrice(req.Price),
			Qty:     req.Qty,
		}
		order.SetDisplayValues(req.Price, req.QtyText)
	}
	printResult(order, func() { renderSingleOrder(order) })
	return nil
}

func parseDisplayPrice(value string) float64 {
	price, _ := strconv.ParseFloat(value, qtyParseBitSize)
	return price
}

func handleOrderConfirmation(ctx context.Context, err error, prompt string) (string, error) {
	var required *service.OrderConfirmationRequiredError
	if !errors.As(err, &required) {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "Broker requires secondary confirmation. ConfirmID: %s\n", required.ConfirmID)
	if !confirmAction(prompt) {
		return "", fmt.Errorf("order confirmation cancelled")
	}
	orderID, err := tradeSvc.ConfirmOrder(ctx, service.OrderConfirmRequest{
		Account:   required.Account,
		ConfirmID: required.ConfirmID,
		Exchange:  required.Exchange,
	})
	return orderID, err
}

// buildModifyOrderRequest parses flags into a ModifyOrderRequest.
func buildModifyOrderRequest() (service.ModifyOrderRequest, error) {
	if err := service.ValidateClientRequestID(orderFlags.clientRequestID); err != nil {
		return service.ModifyOrderRequest{}, err
	}
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return service.ModifyOrderRequest{}, fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	qtyText, err := normalizeOptionalDecimal(orderFlags.qty, "qty")
	if err != nil || len(qtyText) == 0 {
		return service.ModifyOrderRequest{}, fmt.Errorf("qty must be greater than 0")
	}
	if len(strings.TrimSpace(orderFlags.exchange)) == 0 {
		return service.ModifyOrderRequest{}, fmt.Errorf("exchange is required")
	}
	qtyValue, _ := strconv.ParseFloat(qtyText, qtyParseBitSize)
	req := service.ModifyOrderRequest{
		ClientRequestID: orderFlags.clientRequestID,
		Account:         account, Exchange: strings.ToUpper(strings.TrimSpace(orderFlags.exchange)),
		Qty: int64(qtyValue), QtyText: qtyText,
	}
	if err := applyModifyOrderOptions(&req); err != nil {
		return service.ModifyOrderRequest{}, err
	}
	return req, nil
}

func applyModifyOrderOptions(req *service.ModifyOrderRequest) error {
	price, err := normalizePriceString(orderFlags.price)
	if err != nil {
		return fmt.Errorf("invalid price: %w", err)
	}
	auxPrice, err := normalizePriceString(orderFlags.auxPrice)
	if err != nil {
		return fmt.Errorf("invalid aux-price: %w", err)
	}
	trailType, err := normalizeChoice(orderFlags.trailType, "trail type", "RATIO", "AMOUNT")
	if err != nil {
		return err
	}
	trailValue, err := normalizeOptionalDecimal(orderFlags.trailValue, "trail-value")
	if err != nil {
		return err
	}
	trailSpread, err := normalizeOptionalDecimal(orderFlags.trailSpread, "trail-spread")
	if err != nil {
		return err
	}
	algoInfo, err := parseOptionalJSONObject(orderFlags.algoInfo, "algo-info")
	if err != nil {
		return err
	}
	req.Price, req.AuxPrice = price, auxPrice
	req.TrailType, req.TrailValue, req.TrailSpread = trailType, trailValue, trailSpread
	req.AlgoInfo = algoInfo
	return nil
}

func modifyOrderPreview(orderID string, req service.ModifyOrderRequest) map[string]any {
	preview := map[string]any{
		"action":    "modify",
		"order_id":  orderID,
		"qty":       orderQuantity(req.QtyText, req.Qty),
		"price":     req.Price,
		"aux_price": req.AuxPrice,
		"exchange":  req.Exchange,
		"account":   req.Account,
	}
	addClientRequestIDPreview(preview, req.ClientRequestID)
	if req.TrailType != "" {
		preview["trail_type"] = req.TrailType
	}
	if req.TrailValue != "" {
		preview["trail_value"] = req.TrailValue
	}
	if req.TrailSpread != "" {
		preview["trail_spread"] = req.TrailSpread
	}
	if len(req.AlgoInfo) > 0 {
		preview["algo_info"] = json.RawMessage(req.AlgoInfo)
	}
	return preview
}

// renderSingleOrder writes a single order as a formatted table to stdout.
func renderSingleOrder(order *service.Order) {
	headers, row := singleOrderColumns(order)
	tw := output.NewTableWriter(os.Stdout, headers...)
	tw.AddRow(row...)
	tw.Render()
}

func singleOrderColumns(order *service.Order) ([]string, []string) {
	headers := []string{orderHeaderID}
	row := []string{order.OrderID}

	addTextOrderColumn(&headers, &row, orderHeaderSymbol, order.Symbol)
	addTextOrderColumn(&headers, &row, orderHeaderSide, formatOrderValue(order.Side, orderSideLabels))
	addTextOrderColumn(&headers, &row, orderHeaderType, formatOrderValue(order.Type, orderTypeLabels))
	addTextOrderColumn(&headers, &row, orderHeaderPrice, nonzeroDecimal(order.PriceText()))
	addTextOrderColumn(&headers, &row, orderHeaderQty, nonzeroDecimal(order.QuantityText()))
	addTextOrderColumn(&headers, &row, orderHeaderFilled, nonzeroDecimal(order.FilledQuantityText()))
	addTextOrderColumn(&headers, &row, orderHeaderStatus, formatOrderValue(order.Status, orderStatusLabels))
	addTextOrderColumn(&headers, &row, orderHeaderTime, formatTimestamp(order.CreateTime))

	return headers, row
}

func addTextOrderColumn(headers *[]string, row *[]string, header string, value string) {
	if len(value) == 0 || value == "-" {
		return
	}
	*headers = append(*headers, header)
	*row = append(*row, value)
}

func nonzeroDecimal(value string) string {
	parsed, err := strconv.ParseFloat(value, qtyParseBitSize)
	if err != nil || parsed <= 0 {
		return ""
	}
	return value
}

// runCancelOrder handles the cancel subcommand.
func runCancelOrder(cmd *cobra.Command, args []string) error {
	orderID := args[0]
	req, err := buildCancelOrderRequest()
	if err != nil {
		return err
	}
	proceed, err := gateTradeExecution(
		dryrun.OnOrder("cancel", orderID),
		orderFlags.execute,
		cancelOrderPreview(orderID, req),
	)
	if err != nil || !proceed {
		return err
	}
	req.ClientRequestID, err = ensureClientRequestID(req.ClientRequestID)
	if err != nil {
		return err
	}
	ctx := cmdContext(cmd)

	var headers http.Header
	req.ResponseHeaders = &headers
	err = tradeSvc.CancelOrder(ctx, orderID, req)
	reportOrderIdempotency(headers, err, req.ClientRequestID)
	if err != nil {
		if _, confirmErr := handleOrderConfirmation(ctx, err, "Confirm order cancellation with broker?"); confirmErr != nil {
			return fmt.Errorf("cancelling order: %w", confirmErr)
		}
		fmt.Fprintf(os.Stdout, "Order cancelled: %s\n", orderID)
		return nil
	}

	fmt.Fprintf(os.Stdout, "Order cancelled: %s\n", orderID)
	return nil
}

func cancelOrderPreview(orderID string, req service.CancelOrderRequest) map[string]any {
	preview := map[string]any{
		"action": "cancel", "order_id": orderID,
		"exchange": req.Exchange, "account": req.Account,
	}
	addClientRequestIDPreview(preview, req.ClientRequestID)
	return preview
}

// buildCancelOrderRequest parses flags into a CancelOrderRequest.
func buildCancelOrderRequest() (service.CancelOrderRequest, error) {
	if err := service.ValidateClientRequestID(orderFlags.clientRequestID); err != nil {
		return service.CancelOrderRequest{}, err
	}
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return service.CancelOrderRequest{}, fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	if len(strings.TrimSpace(orderFlags.exchange)) == 0 {
		return service.CancelOrderRequest{}, fmt.Errorf("exchange is required")
	}
	return service.CancelOrderRequest{
		ClientRequestID: orderFlags.clientRequestID,
		Account:         account,
		Exchange:        strings.ToUpper(strings.TrimSpace(orderFlags.exchange)),
	}, nil
}

// runListOrders handles the list subcommand.
func runListOrders(cmd *cobra.Command, args []string) error {
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	ctx := cmdContext(cmd)

	req := service.OpenOrdersRequest{
		Account:  account,
		Market:   strings.TrimSpace(orderFlags.market),
		PageSize: orderFlags.pageSize,
		PageFlag: orderFlags.pageFlag,
	}
	orders, err := tradeSvc.ListOpenOrders(ctx, req)
	if err != nil {
		return fmt.Errorf("listing open orders: %w", err)
	}

	printResult(orders, func() {
		renderOrderTable(orders)
	})
	return nil
}

// runHistoryOrders handles the history subcommand.
func runHistoryOrders(cmd *cobra.Command, args []string) error {
	req, err := buildHistoryOrdersRequest()
	if err != nil {
		return err
	}
	ctx := cmdContext(cmd)
	orders, err := tradeSvc.ListHistoryOrders(ctx, req)
	if err != nil {
		return fmt.Errorf("listing history orders: %w", err)
	}
	printResult(orders, func() {
		renderOrderTable(orders)
	})
	return nil
}

func buildHistoryOrdersRequest() (service.HistoryOrdersRequest, error) {
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return service.HistoryOrdersRequest{}, fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	code, err := parseOptionalFutuCode(orderFlags.symbol)
	if err != nil {
		return service.HistoryOrdersRequest{}, err
	}
	return service.HistoryOrdersRequest{
		PageFlag: orderFlags.pageFlag,
		Account:  account,
		Market:   strings.TrimSpace(orderFlags.market),
		Start:    orderFlags.start,
		End:      orderFlags.end,
		Symbol:   code,
		PageSize: orderFlags.pageSize,
	}, nil
}

// runOrderDetails handles the detail subcommand.
func runOrderDetails(cmd *cobra.Command, args []string) error {
	req, err := buildOrderDetailsRequest(args)
	if err != nil {
		return err
	}
	ctx := cmdContext(cmd)
	orders, err := tradeSvc.GetOrderDetails(ctx, req)
	if err != nil {
		return fmt.Errorf("getting order details: %w", err)
	}
	printResult(orders, func() {
		renderOrderDetails(orders)
	})
	return nil
}

func buildOrderDetailsRequest(orderIDs []string) (service.OrderDetailsRequest, error) {
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return service.OrderDetailsRequest{}, fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	exchange := strings.ToUpper(strings.TrimSpace(orderFlags.exchange))
	if len(exchange) == 0 {
		return service.OrderDetailsRequest{}, fmt.Errorf("exchange is required")
	}
	return service.OrderDetailsRequest{
		Account:  account,
		Exchange: exchange,
		OrderIDs: orderIDs,
	}, nil
}

// runMaxOrderQty handles the max-qty subcommand.
func runOrderFees(cmd *cobra.Command, args []string) error {
	account, err := cmd.Flags().GetString("account")
	if err != nil {
		return fmt.Errorf("reading account flag: %w", err)
	}
	account = resolveAccount(account)
	if len(account) == 0 {
		return fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	ctx := cmdContext(cmd)
	fees, err := tradeSvc.GetOrderFees(ctx, account, strings.TrimSpace(args[0]))
	if err != nil {
		return fmt.Errorf("fetching order fees: %w", err)
	}
	printResult(fees, func() {
		renderOrderFeesTable(fees)
	})
	return nil
}

func renderOrderFeesTable(fees *service.OrderFees) {
	tw := output.NewTableWriter(os.Stdout, "Type", "Amount")
	for _, item := range fees.Fees {
		tw.AddRow(item.Type, item.Amount)
	}
	tw.Render()
	fmt.Fprintf(os.Stdout, "Total: %s %s (order %s)\n", fees.TotalFee, fees.Currency, fees.OrderID)
}

func runComboInfo(cmd *cobra.Command, args []string) error {
	req, err := buildComboTradingInfoRequest(args[0])
	if err != nil {
		return err
	}
	info, err := tradeSvc.GetComboTradingInfo(cmdContext(cmd), req)
	if err != nil {
		return fmt.Errorf("querying combo trading info: %w", err)
	}
	printResult(info, func() {
		renderComboTradingInfo(info)
	})
	return nil
}

func buildComboTradingInfoRequest(rawQty string) (service.ComboTradingInfoRequest, error) {
	qty, err := strconv.ParseInt(rawQty, qtyParseBase, qtyParseBitSize)
	if err != nil || qty <= 0 {
		return service.ComboTradingInfoRequest{}, fmt.Errorf("quantity must be greater than 0")
	}
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return service.ComboTradingInfoRequest{}, fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	side, err := normalizeOrderSide(orderFlags.side)
	if err != nil {
		return service.ComboTradingInfoRequest{}, err
	}
	price, err := normalizePriceString(orderFlags.price)
	if err != nil || price == "" {
		return service.ComboTradingInfoRequest{}, fmt.Errorf("price is required")
	}
	multiLegInfo, err := parseMultiLegInfo(orderFlags.multiLegInfo)
	if err != nil {
		return service.ComboTradingInfoRequest{}, err
	}
	if len(multiLegInfo) == 0 {
		return service.ComboTradingInfoRequest{}, fmt.Errorf("multi-leg-info is required")
	}
	return service.ComboTradingInfoRequest{
		Account:      account,
		MultiLegInfo: multiLegInfo,
		Price:        price,
		Qty:          qty,
		Side:         side,
		OrderID:      strings.TrimSpace(orderFlags.orderID),
	}, nil
}

func renderComboTradingInfo(info *service.ComboTradingInfo) {
	tw := output.NewTableWriter(os.Stdout, tradingInfoHeaderKey, tradingInfoHeaderValue)
	tw.AddRow("Option Buying Power", string(info.OptionBuyingPower))
	tw.AddRow("Buying Power Decrease", string(info.BuyingPowerDecrease))
	tw.Render()
	if len(info.MarginPreviews) == 0 {
		return
	}
	fmt.Fprintln(os.Stdout)
	previews := output.NewTableWriter(os.Stdout, "Margin Item", "Change")
	for _, preview := range info.MarginPreviews {
		previews.AddRow(preview.Name, string(preview.IncValue))
	}
	previews.Render()
}

func runMaxOrderQty(cmd *cobra.Command, args []string) error {
	req, err := buildTradingInfoRequest(args[0])
	if err != nil {
		return err
	}
	ctx := cmdContext(cmd)
	req.SubAccountID, err = resolveSubAccountID(ctx, req.Account, orderFlags.subAccount)
	if err != nil {
		return err
	}
	info, err := tradeSvc.GetTradingInfo(ctx, req)
	if err != nil {
		return fmt.Errorf("querying max order quantity: %w", err)
	}
	printResult(info, func() {
		renderTradingInfoTable(info)
	})
	return nil
}

func buildTradingInfoRequest(rawSymbol string) (service.TradingInfoRequest, error) {
	sym, err := symbol.Parse(rawSymbol)
	if err != nil {
		return service.TradingInfoRequest{}, fmt.Errorf("parsing symbol: %w", err)
	}
	account := resolveAccount(orderFlags.account)
	if len(account) == 0 {
		return service.TradingInfoRequest{}, fmt.Errorf("account ID is required; use --account or configure default_account")
	}
	orderType, err := normalizeOrderType(orderFlags.typ)
	if err != nil {
		return service.TradingInfoRequest{}, err
	}
	price, err := parseOptionalPrice(orderFlags.price)
	if err != nil {
		return service.TradingInfoRequest{}, fmt.Errorf("invalid price: %w", err)
	}
	session, err := normalizeTradingSession(orderFlags.session)
	if err != nil {
		return service.TradingInfoRequest{}, err
	}
	return service.TradingInfoRequest{
		Account:    account,
		Code:       sym.FutuCode(),
		OrderType:  orderType,
		Price:      price,
		OrderID:    strings.TrimSpace(orderFlags.orderID),
		PositionID: strings.TrimSpace(orderFlags.positionID),
		Session:    session,
	}, nil
}

func parseOptionalPrice(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) == 0 {
		return "", nil
	}
	price, err := strconv.ParseFloat(value, qtyParseBitSize)
	if err != nil || price <= 0 {
		return "", fmt.Errorf("must be a positive number")
	}
	return value, nil
}

func renderTradingInfoTable(info *service.TradingInfo) {
	tw := output.NewTableWriter(os.Stdout, tradingInfoHeaderKey, tradingInfoHeaderValue)
	tw.AddRow(tradingInfoLabelMaxCashBuy, string(info.MaxCashBuy))
	tw.AddRow(tradingInfoLabelMaxCashMarginBuy, string(info.MaxCashAndMarginBuy))
	tw.AddRow(tradingInfoLabelMaxPositionSell, string(info.MaxPositionSell))
	tw.AddRow(tradingInfoLabelMaxSellShort, string(info.MaxSellShort))
	tw.AddRow(tradingInfoLabelMaxBuyBack, string(info.MaxBuyBack))
	tw.AddRow(tradingInfoLabelLongRequiredIM, string(info.LongRequiredIM))
	tw.AddRow(tradingInfoLabelShortRequiredIM, string(info.ShortRequiredIM))
	tw.Render()
}

func renderOrderDetails(orders []service.Order) {
	for i := range orders {
		if i > 0 {
			fmt.Fprintln(os.Stdout)
		}
		renderOrderDetail(&orders[i])
	}
}

func renderOrderDetail(order *service.Order) {
	tw := output.NewTableWriter(os.Stdout, orderDetailHeaderField, orderDetailHeaderValue)
	tw.AddRow("order_id", order.OrderID)
	tw.AddRow("symbol", order.Symbol)
	tw.AddRow("side", formatOrderValue(order.Side, orderSideLabels))
	tw.AddRow("type", formatOrderValue(order.Type, orderTypeLabels))
	tw.AddRow("price", order.PriceText())
	tw.AddRow("qty", order.QuantityText())
	tw.AddRow("filled_qty", order.FilledQuantityText())
	tw.AddRow("status", formatOrderValue(order.Status, orderStatusLabels))
	tw.AddRow("create_time", formatTimestamp(order.CreateTime))
	for _, key := range sortedOrderExtraKeys(order.Extra) {
		tw.AddRow(key, formatDetailValue(key, order.Extra[key]))
	}
	tw.Render()
}

func sortedOrderExtraKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func formatDetailValue(key string, value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		if strings.HasSuffix(key, "_time") {
			return formatTimestamp(int64(typed))
		}
		return strconv.FormatFloat(typed, 'f', -1, qtyParseBitSize)
	case bool:
		return strconv.FormatBool(typed)
	default:
		data, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(data)
	}
}

// renderOrderTable writes a list of orders as a formatted table to stdout.
func renderOrderTable(orders []service.Order) {
	tw := output.NewTableWriter(os.Stdout,
		orderHeaderID, orderHeaderSymbol, orderHeaderSide, orderHeaderType,
		orderHeaderPrice, orderHeaderQty, orderHeaderFilled, orderHeaderStatus,
		orderHeaderTime,
	)

	for i := range orders {
		tw.AddRow(orderToRow(&orders[i])...)
	}
	tw.Render()
}

// orderToRow converts an Order into a slice of formatted strings for table output.
func orderToRow(o *service.Order) []string {
	return []string{
		o.OrderID,
		o.Symbol,
		formatOrderValue(o.Side, orderSideLabels),
		formatOrderValue(o.Type, orderTypeLabels),
		o.PriceText(),
		o.QuantityText(),
		o.FilledQuantityText(),
		formatOrderValue(o.Status, orderStatusLabels),
		formatTimestamp(o.CreateTime),
	}
}

func formatOrderValue(value string, labels map[string]string) string {
	if len(value) == 0 {
		return ""
	}
	label, ok := labels[value]
	if !ok {
		return value
	}
	return value + "(" + label + ")"
}
