package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/futunn/futu/internal/client"
)

// Endpoint names for trade API routes.
const (
	endpointOrderPlace      = "trade.order.place"
	endpointOrderModify     = "trade.order.modify"
	endpointOrderCancel     = "trade.order.cancel"
	endpointOrderConfirm    = "trade.order.confirm"
	endpointOrderOpen       = "trade.order.open"
	endpointOrderHistory    = "trade.order.history"
	endpointOrderDetail     = "trade.order.detail"
	endpointPosition        = "trade.position"
	endpointDealToday       = "trade.deal.today"
	endpointDealHistory     = "trade.deal.history"
	endpointAccountList     = "trade.account.list"
	endpointAccountFund     = "trade.account.funds"
	endpointAccountInfo     = "trade.account.info"
	endpointComboInfo       = "trade.combo.info"
	endpointOrderFees       = "trade.order.fees"
	endpointMarginRatio     = "trade.margin_ratio"
	endpointAccountCashLogs = "trade.account.cash_logs"
	accountAPIStatusOK      = "ok"

	defaultCashLogsPageSize = 10
	maxCashLogsPageSize     = 20

	DefaultTradingMarket = "HK"
	DefaultPageSize      = 50
	minPageSize          = 1
	maxPageSize          = 100
)

// TradeService provides access to trading and account endpoints.
type TradeService struct {
	client *client.Client
}

// NewTradeService creates a new TradeService backed by the given client.
func NewTradeService(c *client.Client) *TradeService {
	return &TradeService{client: c}
}

// --- Request / response types ---

// Order represents a trading order.
type Order struct {
	OrderID                           string         `json:"order_id"`
	Symbol                            string         `json:"symbol"`
	Side                              string         `json:"side"` // "BUY"/"SELL"
	Type                              string         `json:"type"` // "LIMIT"/"MARKET"
	Price                             float64        `json:"price"`
	Qty                               int64          `json:"qty"`
	FilledQty                         int64          `json:"filled_qty"`
	Status                            string         `json:"status"`
	CreateTime                        int64          `json:"create_time"`
	Extra                             map[string]any `json:"-"`
	priceText, qtyText, filledQtyText string
}

type orderWire struct {
	OrderID     string          `json:"order_id"`
	Symbol      string          `json:"symbol"`
	Code        string          `json:"code"`
	Side        string          `json:"side"`
	TradeSide   string          `json:"trd_side"`
	Type        string          `json:"type"`
	OrderType   string          `json:"order_type"`
	Price       json.RawMessage `json:"price"`
	Qty         json.RawMessage `json:"qty"`
	FilledQty   json.RawMessage `json:"filled_qty"`
	DealtQty    json.RawMessage `json:"dealt_qty"`
	Status      string          `json:"status"`
	OrderStatus string          `json:"order_status"`
	CreateTime  int64           `json:"create_time"`
}

// UnmarshalJSON accepts both the legacy CLI shape and the official trading API
// order shape documented in docs/trading-naming-dictionary.md.
func (o *Order) UnmarshalJSON(data []byte) error {
	var wire orderWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}

	price, err := decodeFloat(wire.Price)
	if err != nil {
		return fmt.Errorf("decode price: %w", err)
	}
	qty, err := decodeInt64(wire.Qty)
	if err != nil {
		return fmt.Errorf("decode qty: %w", err)
	}
	filledQty, err := decodeInt64(firstRaw(wire.FilledQty, wire.DealtQty))
	if err != nil {
		return fmt.Errorf("decode filled quantity: %w", err)
	}

	priceText, _ := decodeStringOrNumber(wire.Price)
	qtyText, _ := decodeStringOrNumber(wire.Qty)
	filledText, _ := decodeStringOrNumber(firstRaw(wire.FilledQty, wire.DealtQty))

	*o = Order{
		OrderID:    wire.OrderID,
		Symbol:     firstString(wire.Symbol, wire.Code),
		Side:       firstString(wire.Side, wire.TradeSide),
		Type:       firstString(wire.Type, wire.OrderType),
		Price:      price,
		Qty:        qty,
		FilledQty:  filledQty,
		Status:     firstString(wire.Status, wire.OrderStatus),
		CreateTime: wire.CreateTime,
		Extra:      extraOrderFields(data),
		priceText:  priceText, qtyText: qtyText, filledQtyText: filledText,
	}
	return nil
}

func (o Order) MarshalJSON() ([]byte, error) {
	values := make(map[string]any, len(o.Extra)+orderJSONBaseFieldCount)
	for key, value := range o.Extra {
		values[key] = value
	}
	values["order_id"] = o.OrderID
	values["symbol"] = o.Symbol
	values["side"] = o.Side
	values["type"] = o.Type
	values["price"] = o.Price
	values["qty"] = o.Qty
	values["filled_qty"] = o.FilledQty
	if len(o.priceText) > 0 {
		values["price"] = o.priceText
	}
	if len(o.qtyText) > 0 {
		values["qty"] = o.qtyText
	}
	if len(o.filledQtyText) > 0 {
		values["filled_qty"] = o.filledQtyText
	}
	values["status"] = o.Status
	values["create_time"] = o.CreateTime
	return json.Marshal(values)
}

const (
	qtyFormatBase           = 10
	bitSize64               = 64
	orderTypeModified       = "MODIFIED"
	orderJSONBaseFieldCount = 9
	dealJSONBaseFieldCount  = 12
)

var canonicalOrderFields = map[string]bool{
	"order_id":     true,
	"symbol":       true,
	"code":         true,
	"side":         true,
	"trd_side":     true,
	"type":         true,
	"order_type":   true,
	"price":        true,
	"qty":          true,
	"filled_qty":   true,
	"dealt_qty":    true,
	"status":       true,
	"order_status": true,
	"create_time":  true,
}

var canonicalDealFields = map[string]bool{
	"deal_id":             true,
	"order_id":            true,
	"symbol":              true,
	"code":                true,
	"stock_name":          true,
	"side":                true,
	"trd_side":            true,
	"price":               true,
	"qty":                 true,
	"time":                true,
	"create_time":         true,
	"updated_time":        true,
	"update_time":         true,
	"status":              true,
	"counter_broker_id":   true,
	"counter_broker_name": true,
}

// PlaceOrderRequest is the payload for placing a new order.
type PlaceOrderRequest struct {
	ClientRequestID  string          `json:"-"`
	ResponseHeaders  *http.Header    `json:"-"`
	Account          string          `json:"-"`
	Code             string          `json:"code"`
	Side             string          `json:"side"`
	OrderType        string          `json:"order_type"`
	Price            string          `json:"-"`
	Qty              int64           `json:"-"`
	TimeInForce      string          `json:"time_in_force"`
	LotType          string          `json:"lot_type,omitempty"`
	Remark           string          `json:"remark,omitempty"`
	Session          string          `json:"session,omitempty"`
	AuxPrice         string          `json:"-"`
	OrderClass       string          `json:"order_class,omitempty"`
	MultiLegInfo     json.RawMessage `json:"multi_leg_info,omitempty"`
	SubAccountID     string          `json:"-"`
	PositionID       string          `json:"-"`
	ExpireTime       uint64          `json:"-"`
	TrailType        string          `json:"-"`
	TrailValue       string          `json:"-"`
	TrailSpread      string          `json:"-"`
	PositionOpenType string          `json:"-"`
	AlgoInfo         json.RawMessage `json:"-"`
	QtyText          string          `json:"-"`
}

type placeOrderPayload struct {
	ClientRequestID  string          `json:"client_request_id,omitempty"`
	Code             string          `json:"code,omitempty"`
	Side             string          `json:"side"`
	OrderType        string          `json:"order_type"`
	Qty              string          `json:"qty"`
	Price            string          `json:"price,omitempty"`
	TimeInForce      string          `json:"time_in_force"`
	LotType          string          `json:"lot_type,omitempty"`
	Remark           string          `json:"remark,omitempty"`
	Session          string          `json:"session,omitempty"`
	AuxPrice         string          `json:"aux_price,omitempty"`
	OrderClass       string          `json:"order_class,omitempty"`
	MultiLegInfo     json.RawMessage `json:"multi_leg_info,omitempty"`
	SubAccountID     string          `json:"sub_acc_id,omitempty"`
	PositionID       string          `json:"position_id,omitempty"`
	ExpireTime       uint64          `json:"expire_time,omitempty"`
	TrailType        string          `json:"trail_type,omitempty"`
	TrailValue       string          `json:"trail_value,omitempty"`
	TrailSpread      string          `json:"trail_spread,omitempty"`
	PositionOpenType string          `json:"position_open_type,omitempty"`
	AlgoInfo         json.RawMessage `json:"algo_info,omitempty"`
}

// ModifyOrderRequest is the payload for modifying an existing order.
type ModifyOrderRequest struct {
	ClientRequestID string          `json:"-"`
	ResponseHeaders *http.Header    `json:"-"`
	Account         string          `json:"-"`
	Exchange        string          `json:"exchange"`
	Qty             int64           `json:"-"`
	Price           string          `json:"-"`
	AuxPrice        string          `json:"-"`
	TrailType       string          `json:"-"`
	TrailValue      string          `json:"-"`
	TrailSpread     string          `json:"-"`
	AlgoInfo        json.RawMessage `json:"-"`
	QtyText         string          `json:"-"`
}

type modifyOrderPayload struct {
	ClientRequestID string          `json:"client_request_id,omitempty"`
	Exchange        string          `json:"exchange"`
	Qty             string          `json:"qty"`
	Price           string          `json:"price,omitempty"`
	AuxPrice        string          `json:"aux_price,omitempty"`
	TrailType       string          `json:"trail_type,omitempty"`
	TrailValue      string          `json:"trail_value,omitempty"`
	TrailSpread     string          `json:"trail_spread,omitempty"`
	AlgoInfo        json.RawMessage `json:"algo_info,omitempty"`
}

// CancelOrderRequest is the payload for cancelling an existing order.
type CancelOrderRequest struct {
	ClientRequestID string       `json:"-"`
	ResponseHeaders *http.Header `json:"-"`
	Account         string       `json:"-"`
	Exchange        string       `json:"exchange"`
}

type OrderConfirmRequest struct {
	Account   string
	ConfirmID string
	Exchange  string
}

type orderConfirmPayload struct {
	ConfirmID string `json:"confirm_id"`
	Exchange  string `json:"exchange,omitempty"`
}

// TradingInfoRequest is the query for maximum tradable quantities.
type TradingInfoRequest struct {
	Account      string
	Code         string
	OrderType    string
	Price        string
	OrderID      string
	SubAccountID string
	PositionID   string
	Session      string
}

// OpenOrdersRequest holds parameters for querying open (incomplete) orders.
type OpenOrdersRequest struct {
	Account  string
	Market   string
	PageSize int
	PageFlag string
}

// HistoryOrdersRequest holds parameters for querying historical orders.
type HistoryOrdersRequest struct {
	Account  string
	Market   string
	Start    int64
	End      int64
	Symbol   string
	PageSize int
	PageFlag string
}

// OrderDetailsRequest holds parameters for querying order details.
type OrderDetailsRequest struct {
	Account  string
	Exchange string
	OrderIDs []string
}

type orderDetailsPayload struct {
	OrderIDs []string `json:"order_ids"`
	Exchange string   `json:"exchange"`
}

type OrderConfirmationRequiredError struct {
	Account   string
	ConfirmID string
	Exchange  string
}

// OrderJumpRequiredError means the broker requires the user to continue in a browser.
type OrderJumpRequiredError struct {
	URL     string
	Message string
}

func (e *OrderJumpRequiredError) Error() string {
	if e.Message == "" {
		return "open this URL in a browser to continue: " + e.URL
	}
	return e.Message + "; open this URL in a browser to continue: " + e.URL
}

func (e *OrderConfirmationRequiredError) Error() string {
	return "order confirmation required"
}

// Position side constants returned by the positions API.
const (
	PositionSideNone  = "NONE"
	PositionSideLong  = "LONG"
	PositionSideShort = "SHORT"
)

// Position represents a held position in a security.
type Position struct {
	PositionSide      string  `json:"position_side"`
	Code              string  `json:"code"`
	StockName         string  `json:"stock_name"`
	PositionID        string  `json:"position_id,omitempty"`
	Qty               Decimal `json:"qty"`
	CanSellQty        Decimal `json:"can_sell_qty"`
	Currency          string  `json:"currency"`
	NominalPrice      Decimal `json:"nominal_price"`
	CostPrice         Decimal `json:"cost_price"`
	CostPriceValid    bool    `json:"cost_price_valid"`
	MarketVal         Decimal `json:"market_val"`
	PLRatio           Decimal `json:"pl_ratio"`
	PLRatioValid      bool    `json:"pl_ratio_valid"`
	PLVal             Decimal `json:"pl_val"`
	PLValValid        bool    `json:"pl_val_valid"`
	TodayPLVal        Decimal `json:"today_pl_val"`
	TodayTrdVal       Decimal `json:"today_trd_val"`
	TodayBuyQty       Decimal `json:"today_buy_qty"`
	TodayBuyVal       Decimal `json:"today_buy_val"`
	TodaySellQty      Decimal `json:"today_sell_qty"`
	TodaySellVal      Decimal `json:"today_sell_val"`
	UnrealizedPL      Decimal `json:"unrealized_pl"`
	RealizedPL        Decimal `json:"realized_pl"`
	SecurityType      string  `json:"security_type,omitempty"`
	OpenTime          int64   `json:"open_time,omitempty"`
	SubAccType        string  `json:"sub_acc_type,omitempty"`
	MarginTradingType string  `json:"margin_trading_type,omitempty"`
	MarginPeriodType  string  `json:"margin_period_type,omitempty"`
	MarginRate        string  `json:"margin_rate,omitempty"`
	CollateralQty     Decimal `json:"collateral_qty,omitempty"`
	CoveredQty        Decimal `json:"covered_qty,omitempty"`
}

// PositionFilter holds optional query parameters for the positions API.
type PositionFilter struct {
	Code          string
	PLRatioMin    string
	PLRatioMax    string
	AssetCategory string
}

// Deal represents a single executed trade.
type Deal struct {
	DealID             string         `json:"deal_id"`
	OrderID            string         `json:"order_id"`
	Symbol             string         `json:"symbol"`
	StockName          string         `json:"stock_name"`
	Side               string         `json:"side"`
	Price              float64        `json:"price"`
	Qty                int64          `json:"qty"`
	Time               int64          `json:"time"`
	UpdatedTime        int64          `json:"updated_time"`
	Status             string         `json:"status"`
	CounterBrokerID    string         `json:"counter_broker_id"`
	CounterBrokerName  string         `json:"counter_broker_name"`
	Extra              map[string]any `json:"-"`
	priceText, qtyText string
}

// TodayDealsRequest holds parameters for querying today's fills.
type TodayDealsRequest struct {
	Account  string
	Market   string
	PageSize int
	PageFlag string
}

// HistoryDealsRequest holds parameters for querying historical fills.
type HistoryDealsRequest struct {
	Account  string
	Market   string
	Start    int64
	End      int64
	Symbol   string
	PageSize int
	PageFlag string
}

type dealWire struct {
	DealID            string          `json:"deal_id"`
	OrderID           string          `json:"order_id"`
	Symbol            string          `json:"symbol"`
	Code              string          `json:"code"`
	StockName         string          `json:"stock_name"`
	Side              string          `json:"side"`
	TradeSide         string          `json:"trd_side"`
	Price             json.RawMessage `json:"price"`
	Qty               json.RawMessage `json:"qty"`
	Time              int64           `json:"time"`
	CreateTime        int64           `json:"create_time"`
	UpdatedTime       int64           `json:"updated_time"`
	UpdateTime        int64           `json:"update_time"`
	Status            string          `json:"status"`
	CounterBrokerID   json.RawMessage `json:"counter_broker_id"`
	CounterBrokerName string          `json:"counter_broker_name"`
}

func (d *Deal) UnmarshalJSON(data []byte) error {
	var wire dealWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	price, err := decodeFloat(wire.Price)
	if err != nil {
		return fmt.Errorf("decode deal price: %w", err)
	}
	qty, err := decodeInt64(wire.Qty)
	if err != nil {
		return fmt.Errorf("decode deal qty: %w", err)
	}
	brokerID, err := decodeStringOrNumber(wire.CounterBrokerID)
	if err != nil {
		return fmt.Errorf("decode counter broker id: %w", err)
	}
	priceText, _ := decodeStringOrNumber(wire.Price)
	qtyText, _ := decodeStringOrNumber(wire.Qty)

	*d = Deal{
		DealID:            wire.DealID,
		OrderID:           wire.OrderID,
		Symbol:            firstString(wire.Symbol, wire.Code),
		StockName:         wire.StockName,
		Side:              firstString(wire.Side, wire.TradeSide),
		Price:             price,
		Qty:               qty,
		Time:              firstInt64(wire.Time, wire.CreateTime),
		UpdatedTime:       firstInt64(wire.UpdateTime, wire.UpdatedTime),
		Status:            wire.Status,
		CounterBrokerID:   brokerID,
		CounterBrokerName: wire.CounterBrokerName,
		Extra:             extraDealFields(data),
		priceText:         priceText, qtyText: qtyText,
	}
	return nil
}

func (d Deal) MarshalJSON() ([]byte, error) {
	values := make(map[string]any, len(d.Extra)+dealJSONBaseFieldCount)
	for key, value := range d.Extra {
		values[key] = value
	}
	values["deal_id"] = d.DealID
	values["order_id"] = d.OrderID
	values["symbol"] = d.Symbol
	values["stock_name"] = d.StockName
	values["side"] = d.Side
	values["price"] = d.Price
	values["qty"] = d.Qty
	if len(d.priceText) > 0 {
		values["price"] = d.priceText
	}
	if len(d.qtyText) > 0 {
		values["qty"] = d.qtyText
	}
	values["time"] = d.Time
	values["updated_time"] = d.UpdatedTime
	values["status"] = d.Status
	values["counter_broker_id"] = d.CounterBrokerID
	values["counter_broker_name"] = d.CounterBrokerName
	return json.Marshal(values)
}

// SetDisplayValues retains the exact submitted values after broker confirmation.
func (o *Order) SetDisplayValues(price, qty string) {
	o.priceText = price
	o.qtyText = qty
}

// PriceText and QuantityText preserve the API's decimal strings for display.
func (o Order) PriceText() string {
	if len(o.priceText) > 0 {
		return o.priceText
	}
	return strconv.FormatFloat(o.Price, 'f', 3, 64)
}
func (o Order) QuantityText() string {
	if len(o.qtyText) > 0 {
		return o.qtyText
	}
	return strconv.FormatInt(o.Qty, 10)
}
func (o Order) FilledQuantityText() string {
	if len(o.filledQtyText) > 0 {
		return o.filledQtyText
	}
	return strconv.FormatInt(o.FilledQty, 10)
}
func (d Deal) PriceText() string {
	if len(d.priceText) > 0 {
		return d.priceText
	}
	return strconv.FormatFloat(d.Price, 'f', 3, 64)
}
func (d Deal) QuantityText() string {
	if len(d.qtyText) > 0 {
		return d.qtyText
	}
	return strconv.FormatInt(d.Qty, 10)
}

// Account represents a trading account.
type Account struct {
	FutuID                string       `json:"futu_id"`
	AccountID             string       `json:"account_id"`
	AccountNo             string       `json:"account_card_number"`
	UniversalAccountNo    string       `json:"univs_account_card_number"`
	MemberID              string       `json:"member_id"`
	Type                  string       `json:"acc_type"`
	Channel               string       `json:"channel"`
	AccountChannel        string       `json:"account_channel"`
	SecurityFirm          string       `json:"security_firm"`
	Name                  string       `json:"name"`
	EnabledTradingMarkets []int        `json:"enable_market"`
	SubAccounts           []SubAccount `json:"sub_accounts,omitempty"`
}

// SubAccount is a tradable JP sub-account. Non-JP accounts omit this list.
type SubAccount struct {
	ID   string `json:"sub_acc_id"`
	Type string `json:"sub_acc_type"`
}

type accountWire struct {
	FutuID                string          `json:"futu_id"`
	AccountID             json.RawMessage `json:"account_id"`
	AccountNo             json.RawMessage `json:"account_card_number"`
	UniversalAccountNo    json.RawMessage `json:"univs_account_card_number"`
	MemberID              string          `json:"member_id"`
	Type                  string          `json:"acc_type"`
	Channel               string          `json:"channel"`
	AccountChannel        string          `json:"account_channel"`
	SecurityFirm          string          `json:"security_firm"`
	Name                  string          `json:"name"`
	EnabledTradingMarkets []int           `json:"enable_market"`
	SubAccounts           []SubAccount    `json:"sub_accounts"`
}

// UnmarshalJSON accepts IDs encoded as either JSON strings or numbers.
func (a *Account) UnmarshalJSON(data []byte) error {
	var wire accountWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	accountID, err := decodeStringOrNumber(wire.AccountID)
	if err != nil {
		return fmt.Errorf("decode account_id: %w", err)
	}
	accountNo, err := decodeStringOrNumber(wire.AccountNo)
	if err != nil {
		return fmt.Errorf("decode account_card_number: %w", err)
	}
	universalAccountNo, err := decodeStringOrNumber(wire.UniversalAccountNo)
	if err != nil {
		return fmt.Errorf("decode univs_account_card_number: %w", err)
	}
	*a = Account{
		FutuID: wire.FutuID, AccountID: accountID, AccountNo: accountNo,
		UniversalAccountNo: universalAccountNo, MemberID: wire.MemberID,
		Type: wire.Type, Channel: wire.Channel,
		AccountChannel: wire.AccountChannel, SecurityFirm: wire.SecurityFirm,
		Name: wire.Name, EnabledTradingMarkets: wire.EnabledTradingMarkets,
		SubAccounts: wire.SubAccounts,
	}
	return nil
}

func decodeStringOrNumber(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", err
		}
		return value, nil
	}
	var value json.Number
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	return value.String(), nil
}

func firstString(values ...string) string {
	for _, value := range values {
		if len(value) > 0 {
			return value
		}
	}
	return ""
}

func firstInt64(values ...int64) int64 {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func firstDealSlice(values ...[]Deal) []Deal {
	for _, value := range values {
		if len(value) > 0 {
			return value
		}
	}
	return nil
}

func firstRaw(values ...json.RawMessage) json.RawMessage {
	for _, value := range values {
		if len(value) > 0 && string(value) != "null" {
			return value
		}
	}
	return nil
}

func extraOrderFields(data []byte) map[string]any {
	var values map[string]any
	if err := json.Unmarshal(data, &values); err != nil {
		return nil
	}
	for key := range canonicalOrderFields {
		delete(values, key)
	}
	if len(values) == 0 {
		return nil
	}
	return values
}

func extraDealFields(data []byte) map[string]any {
	var values map[string]any
	if err := json.Unmarshal(data, &values); err != nil {
		return nil
	}
	for key := range canonicalDealFields {
		delete(values, key)
	}
	if len(values) == 0 {
		return nil
	}
	return values
}

func decodeFloat(raw json.RawMessage) (float64, error) {
	value, err := decodeStringOrNumber(raw)
	if err != nil {
		return 0, err
	}
	if len(strings.TrimSpace(value)) == 0 {
		return 0, nil
	}
	return strconv.ParseFloat(value, bitSize64)
}

func decodeInt64(raw json.RawMessage) (int64, error) {
	value, err := decodeStringOrNumber(raw)
	if err != nil {
		return 0, err
	}
	if len(strings.TrimSpace(value)) == 0 {
		return 0, nil
	}
	parsed, err := strconv.ParseFloat(value, bitSize64)
	if err != nil {
		return 0, err
	}
	return int64(parsed), nil
}

// Funds represents the monetary summary of a trading account.
type Funds struct {
	Power                 Decimal `json:"power"`
	MaxPowerShort         Decimal `json:"max_power_short"`
	TotalAssets           Decimal `json:"total_assets"`
	SecuritiesAssets      Decimal `json:"securities_assets"`
	FundsAssets           Decimal `json:"funds_assets"`
	Cash                  Decimal `json:"cash"`
	MarketValue           Decimal `json:"market_val"`
	LongMarketValue       Decimal `json:"long_mv"`
	ShortMarketValue      Decimal `json:"short_mv"`
	PendingAsset          Decimal `json:"pending_asset"`
	FrozenCash            Decimal `json:"frozen_cash"`
	MaxWithdrawal         Decimal `json:"max_withdrawal"`
	Currency              string  `json:"currency"`
	AvailableFunds        Decimal `json:"available_funds"`
	UnrealizedPL          Decimal `json:"unrealized_pl"`
	RealizedPL            Decimal `json:"realized_pl"`
	RiskStatus            string  `json:"risk_status"`
	InitialMargin         Decimal `json:"initial_margin"`
	MarginCallMargin      Decimal `json:"margin_call_margin"`
	MaintenanceMargin     Decimal `json:"maintenance_margin"`
	HKCash                Decimal `json:"hk_cash"`
	HKAvailableWithdrawal Decimal `json:"hk_avl_withdrawal_cash"`
	HKNetCashPower        Decimal `json:"hk_net_cash_power"`
	USCash                Decimal `json:"us_cash"`
	USAvailableWithdrawal Decimal `json:"us_avl_withdrawal_cash"`
	USNetCashPower        Decimal `json:"us_net_cash_power"`
	JPCash                Decimal `json:"jp_cash"`
	JPAvailableWithdrawal Decimal `json:"jp_avl_withdrawal_cash"`
	JPNetCashPower        Decimal `json:"jp_net_cash_power"`
	CNCash                Decimal `json:"cn_cash"`
	CNAvailableWithdrawal Decimal `json:"cn_avl_withdrawal_cash"`
	CNNetCashPower        Decimal `json:"cn_net_cash_power"`
	SGCash                Decimal `json:"sg_cash"`
	SGAvailableWithdrawal Decimal `json:"sg_avl_withdrawal_cash"`
	SGNetCashPower        Decimal `json:"sg_net_cash_power"`
	KRCash                Decimal `json:"kr_cash"`
	KRAvailableWithdrawal Decimal `json:"kr_avl_withdrawal_cash"`
	KRNetCashPower        Decimal `json:"kr_net_cash_power"`
	MYCash                Decimal `json:"my_cash"`
	MYAvailableWithdrawal Decimal `json:"my_avl_withdrawal_cash"`
	MYNetCashPower        Decimal `json:"my_net_cash_power"`
	AUCash                Decimal `json:"au_cash"`
	AUAvailableWithdrawal Decimal `json:"au_avl_withdrawal_cash"`
	AUNetCashPower        Decimal `json:"au_net_cash_power"`
}

// TradingInfo represents account trading capacity for a single security.
type TradingInfo struct {
	MaxCashBuy          Decimal `json:"max_cash_buy"`
	MaxCashAndMarginBuy Decimal `json:"max_cash_and_margin_buy"`
	MaxPositionSell     Decimal `json:"max_position_sell"`
	MaxSellShort        Decimal `json:"max_sell_short"`
	MaxBuyBack          Decimal `json:"max_buy_back"`
	LongRequiredIM      Decimal `json:"long_required_im"`
	ShortRequiredIM     Decimal `json:"short_required_im"`
}

// Decimal preserves monetary precision and accepts JSON strings or numbers.
type Decimal string

func (d *Decimal) UnmarshalJSON(data []byte) error {
	value, err := decodeStringOrNumber(data)
	if err != nil {
		return err
	}
	*d = Decimal(value)
	return nil
}

// --- API response wrappers ---

type orderResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    Order  `json:"data"`
}

type placeOrderResponse struct {
	Status           string `json:"s"`
	ErrorCode        int    `json:"errcode"`
	ErrorMessage     string `json:"errmsg"`
	NeedOrderConfirm bool   `json:"need_order_confirm"`
	ConfirmID        string `json:"confirm_id"`
	JumpURL          string `json:"jump_url"`
	Data             struct {
		OrderID          string `json:"order_id"`
		NeedOrderConfirm bool   `json:"need_order_confirm"`
		ConfirmID        string `json:"confirm_id"`
		JumpURL          string `json:"jump_url"`
	} `json:"d"`
}

type openOrdersResponse struct {
	Status       string        `json:"s"`
	ErrorCode    int           `json:"errcode"`
	ErrorMessage string        `json:"errmsg"`
	Data         orderListData `json:"d"`
}

type historyOrdersResponse = openOrdersResponse

type orderDetailsResponse struct {
	Status       string     `json:"s"`
	ErrorCode    int        `json:"errcode"`
	ErrorMessage string     `json:"errmsg"`
	Data         orderItems `json:"d"`
}

type orderListData struct {
	Orders    []Order `json:"orders"`
	PageFlag  string  `json:"page_flag"`
	Completed bool    `json:"completed"`
}

func (o *orderListData) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	if data[0] == '[' {
		return json.Unmarshal(data, &o.Orders)
	}
	var wrapped struct {
		Orders    []Order `json:"orders"`
		PageFlag  string  `json:"page_flag"`
		Completed bool    `json:"completed"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	*o = orderListData(wrapped)
	return nil
}

type orderItems []Order

func (o *orderItems) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*o = nil
		return nil
	}
	if data[0] == '[' {
		var orders []Order
		if err := json.Unmarshal(data, &orders); err != nil {
			return err
		}
		*o = orders
		return nil
	}
	var wrapped struct {
		Orders []Order `json:"orders"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	*o = wrapped.Orders
	return nil
}

type positionResponse struct {
	Status       string        `json:"s"`
	ErrorCode    int           `json:"errcode"`
	ErrorMessage string        `json:"errmsg"`
	Data         positionItems `json:"d"`
}

type positionItems []Position

func (p *positionItems) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*p = nil
		return nil
	}
	if data[0] == '[' {
		var positions []Position
		if err := json.Unmarshal(data, &positions); err != nil {
			return err
		}
		*p = positions
		return nil
	}
	var wrapped struct {
		Positions []Position `json:"positions"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	*p = wrapped.Positions
	return nil
}

type dealListResponse struct {
	Status       string       `json:"s"`
	ErrorCode    int          `json:"errcode"`
	ErrorMessage string       `json:"errmsg"`
	Data         dealListData `json:"d"`
}

type dealListData struct {
	Deals     []Deal `json:"order_fills"`
	PageFlag  string `json:"page_flag"`
	Completed bool   `json:"completed"`
}

func (d *dealListData) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	if data[0] == '[' {
		return json.Unmarshal(data, &d.Deals)
	}
	var wrapped struct {
		OrderFills []Deal `json:"order_fills"`
		Orders     []Deal `json:"orders"`
		Fills      []Deal `json:"fills"`
		PageFlag   string `json:"page_flag"`
		Completed  bool   `json:"completed"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	d.Deals = firstDealSlice(wrapped.OrderFills, wrapped.Orders, wrapped.Fills)
	d.PageFlag = wrapped.PageFlag
	d.Completed = wrapped.Completed
	return nil
}

type accountListResponse struct {
	Status       string `json:"s"`
	ErrorCode    int    `json:"errcode"`
	ErrorMessage string `json:"errmsg"`
	Data         struct {
		Accounts []Account `json:"accounts"`
	} `json:"d"`
}

type fundsResponse struct {
	Status       string `json:"s"`
	ErrorCode    int    `json:"errcode"`
	ErrorMessage string `json:"errmsg"`
	Data         Funds  `json:"d"`
}

type tradingInfoResponse struct {
	Status       string      `json:"s"`
	ErrorCode    int         `json:"errcode"`
	ErrorMessage string      `json:"errmsg"`
	Data         TradingInfo `json:"d"`
}

// --- Service methods ---

// PlaceOrder submits a new order and returns the resulting order record.
func (s *TradeService) PlaceOrder(ctx context.Context, req PlaceOrderRequest) (*Order, error) {
	if err := ValidateClientRequestID(req.ClientRequestID); err != nil {
		return nil, err
	}
	payload := newPlaceOrderPayload(req)
	opts := client.CallOpts{
		Body: payload, PathParams: map[string]string{"acc_id": req.Account},
		DisableRetries: len(req.ClientRequestID) == 0, RespectRetryAfter: true, ResponseHeaders: req.ResponseHeaders,
	}

	var resp placeOrderResponse
	if err := s.client.Call(ctx, endpointOrderPlace, opts, &resp); err != nil {
		return nil, fmt.Errorf("place order: %w", err)
	}
	if err := finishOrderAction(req.Account, "", resp); err != nil {
		return nil, err
	}
	if err := ValidatePlacedOrderID(resp.Data.OrderID); err != nil {
		return nil, err
	}
	return newPlacedOrder(req, resp.Data.OrderID), nil
}

// ModifyOrder changes the price and/or quantity of an existing order.
func (s *TradeService) ModifyOrder(ctx context.Context, orderID string, req ModifyOrderRequest) (*Order, error) {
	if err := ValidateClientRequestID(req.ClientRequestID); err != nil {
		return nil, err
	}
	opts := client.CallOpts{
		Body:           newModifyOrderPayload(req),
		DisableRetries: len(req.ClientRequestID) == 0, RespectRetryAfter: true, ResponseHeaders: req.ResponseHeaders,
		PathParams: map[string]string{
			"acc_id":   req.Account,
			"order_id": orderID,
		},
	}

	var resp placeOrderResponse
	if err := s.client.Call(ctx, endpointOrderModify, opts, &resp); err != nil {
		return nil, fmt.Errorf("modify order: %w", err)
	}
	if err := finishOrderAction(req.Account, req.Exchange, resp); err != nil {
		return nil, err
	}
	return newModifiedOrder(orderID, req, resp.Data.OrderID), nil
}

// CancelOrder deletes an existing order.
func (s *TradeService) CancelOrder(ctx context.Context, orderID string, req CancelOrderRequest) error {
	if err := ValidateClientRequestID(req.ClientRequestID); err != nil {
		return err
	}
	opts := client.CallOpts{
		PathParams: map[string]string{
			"acc_id":   req.Account,
			"order_id": orderID,
		},
		Params:         url.Values{"exchange": {req.Exchange}},
		DisableRetries: len(req.ClientRequestID) == 0, RespectRetryAfter: true, ResponseHeaders: req.ResponseHeaders,
	}
	if len(req.ClientRequestID) > 0 {
		opts.Body = struct {
			ClientRequestID string `json:"client_request_id"`
		}{ClientRequestID: req.ClientRequestID}
	}

	var resp placeOrderResponse
	if err := s.client.Call(ctx, endpointOrderCancel, opts, &resp); err != nil {
		return fmt.Errorf("cancel order: %w", err)
	}
	return finishOrderAction(req.Account, req.Exchange, resp)
}

func finishOrderAction(account, exchange string, resp placeOrderResponse) error {
	if err := requireOrderConfirmation(account, resp, exchange); err != nil {
		return err
	}
	if jumpURL := strings.TrimSpace(firstString(resp.JumpURL, resp.Data.JumpURL)); jumpURL != "" {
		return &OrderJumpRequiredError{URL: jumpURL, Message: resp.ErrorMessage}
	}
	return checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage)
}

func requireOrderConfirmation(account string, resp placeOrderResponse, exchange string) error {
	if !resp.NeedOrderConfirm && !resp.Data.NeedOrderConfirm {
		return nil
	}
	confirmID := firstString(resp.ConfirmID, resp.Data.ConfirmID)
	if len(confirmID) == 0 {
		return fmt.Errorf("order confirmation required but confirm_id is empty")
	}
	return &OrderConfirmationRequiredError{
		Account:   account,
		ConfirmID: confirmID,
		Exchange:  exchange,
	}
}

func (s *TradeService) ConfirmOrder(ctx context.Context, req OrderConfirmRequest) (string, error) {
	opts := client.CallOpts{
		Body:       newOrderConfirmPayload(req),
		PathParams: map[string]string{"acc_id": req.Account},
	}

	var resp placeOrderResponse
	if err := s.client.Call(ctx, endpointOrderConfirm, opts, &resp); err != nil {
		return "", fmt.Errorf("confirm order: %w", err)
	}
	if err := finishOrderAction(req.Account, req.Exchange, resp); err != nil {
		return "", err
	}
	return resp.Data.OrderID, nil
}

// ListOpenOrders returns open (incomplete) orders for the given account,
// automatically paginating until all results are fetched.
func (s *TradeService) ListOpenOrders(ctx context.Context, req OpenOrdersRequest) ([]Order, error) {
	var allOrders []Order
	pageFlag := strings.TrimSpace(req.PageFlag)
	for {
		params := newOpenOrdersParams(req, pageFlag)
		opts := client.CallOpts{
			PathParams: map[string]string{"acc_id": req.Account},
			Params:     params,
		}
		var resp openOrdersResponse
		if err := s.client.Call(ctx, endpointOrderOpen, opts, &resp); err != nil {
			return nil, fmt.Errorf("list open orders: %w", err)
		}
		if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
			return nil, err
		}
		allOrders = append(allOrders, resp.Data.Orders...)
		if resp.Data.Completed || len(resp.Data.PageFlag) == 0 {
			break
		}
		pageFlag = resp.Data.PageFlag
	}
	return allOrders, nil
}

// ListHistoryOrders returns historical orders for the given account,
// automatically paginating until all results are fetched.
func (s *TradeService) ListHistoryOrders(ctx context.Context, req HistoryOrdersRequest) ([]Order, error) {
	var allOrders []Order
	pageFlag := strings.TrimSpace(req.PageFlag)
	for {
		params := newHistoryOrdersParams(req, pageFlag)
		opts := client.CallOpts{
			PathParams: map[string]string{"acc_id": req.Account},
			Params:     params,
		}
		var resp historyOrdersResponse
		if err := s.client.Call(ctx, endpointOrderHistory, opts, &resp); err != nil {
			return nil, fmt.Errorf("list history orders: %w", err)
		}
		if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
			return nil, err
		}
		allOrders = append(allOrders, resp.Data.Orders...)
		if resp.Data.Completed || len(resp.Data.PageFlag) == 0 {
			break
		}
		pageFlag = resp.Data.PageFlag
	}
	return allOrders, nil
}

// GetOrderDetails returns detailed order records for the given order IDs.
func (s *TradeService) GetOrderDetails(ctx context.Context, req OrderDetailsRequest) ([]Order, error) {
	opts := client.CallOpts{
		Body:       newOrderDetailsPayload(req),
		PathParams: map[string]string{"acc_id": req.Account},
	}
	var resp orderDetailsResponse
	if err := s.client.Call(ctx, endpointOrderDetail, opts, &resp); err != nil {
		return nil, fmt.Errorf("get order details: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return []Order(resp.Data), nil
}

// GetPositions returns positions for the given account, optionally filtered.
func (s *TradeService) GetPositions(ctx context.Context, account string, filter PositionFilter) ([]Position, error) {
	params := url.Values{}
	if len(filter.Code) > 0 {
		params.Set("code", filter.Code)
	}
	if len(filter.PLRatioMin) > 0 {
		params.Set("pl_ratio_min", filter.PLRatioMin)
	}
	if len(filter.PLRatioMax) > 0 {
		params.Set("pl_ratio_max", filter.PLRatioMax)
	}
	if len(filter.AssetCategory) > 0 {
		params.Set("asset_category", filter.AssetCategory)
	}

	opts := client.CallOpts{
		PathParams: map[string]string{"acc_id": account},
		Params:     params,
	}
	var resp positionResponse
	if err := s.client.Call(ctx, endpointPosition, opts, &resp); err != nil {
		return nil, fmt.Errorf("get positions: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return []Position(resp.Data), nil
}

// ListDeals returns today's fills for the given account using default filters.
func (s *TradeService) ListDeals(ctx context.Context, account string) ([]Deal, error) {
	return s.ListTodayDeals(ctx, TodayDealsRequest{Account: account})
}

// ListTodayDeals returns today's fills for the given account,
// automatically paginating until all results are fetched.
func (s *TradeService) ListTodayDeals(ctx context.Context, req TodayDealsRequest) ([]Deal, error) {
	var allDeals []Deal
	pageFlag := strings.TrimSpace(req.PageFlag)
	for {
		params := newPagedMarketParams(req.Market, req.PageSize, pageFlag)
		opts := client.CallOpts{
			PathParams: map[string]string{"acc_id": req.Account},
			Params:     params,
		}
		var resp dealListResponse
		if err := s.client.Call(ctx, endpointDealToday, opts, &resp); err != nil {
			return nil, fmt.Errorf("list today deals: %w", err)
		}
		if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
			return nil, err
		}
		allDeals = append(allDeals, resp.Data.Deals...)
		if resp.Data.Completed || len(resp.Data.PageFlag) == 0 {
			break
		}
		pageFlag = resp.Data.PageFlag
	}
	return allDeals, nil
}

// ListHistoryDeals returns historical fills for the given account,
// automatically paginating until all results are fetched.
func (s *TradeService) ListHistoryDeals(ctx context.Context, req HistoryDealsRequest) ([]Deal, error) {
	var allDeals []Deal
	pageFlag := strings.TrimSpace(req.PageFlag)
	for {
		params := newHistoryDealsParams(req, pageFlag)
		opts := client.CallOpts{
			PathParams: map[string]string{"acc_id": req.Account},
			Params:     params,
		}
		var resp dealListResponse
		if err := s.client.Call(ctx, endpointDealHistory, opts, &resp); err != nil {
			return nil, fmt.Errorf("list history deals: %w", err)
		}
		if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
			return nil, err
		}
		allDeals = append(allDeals, resp.Data.Deals...)
		if resp.Data.Completed || len(resp.Data.PageFlag) == 0 {
			break
		}
		pageFlag = resp.Data.PageFlag
	}
	return allDeals, nil
}

// ListAccounts returns all trading accounts accessible to the current user.
func (s *TradeService) ListAccounts(ctx context.Context) ([]Account, error) {
	var resp accountListResponse
	if err := s.client.Call(ctx, endpointAccountList, client.CallOpts{}, &resp); err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return resp.Data.Accounts, nil
}

// GetFunds returns the monetary summary for the given account.
func (s *TradeService) GetFunds(ctx context.Context, account, currency, assetCategory string) (*Funds, error) {
	params := url.Values{"currency": {currency}}
	if len(strings.TrimSpace(assetCategory)) > 0 {
		params.Set("asset_category", strings.TrimSpace(assetCategory))
	}
	opts := client.CallOpts{PathParams: map[string]string{"acc_id": account}, Params: params}
	var resp fundsResponse
	if err := s.client.Call(ctx, endpointAccountFund, opts, &resp); err != nil {
		return nil, fmt.Errorf("get funds: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// ComboTradingInfoRequest is the body for a combo options buying-power preview.
type ComboTradingInfoRequest struct {
	Account      string
	MultiLegInfo json.RawMessage
	Price        string
	Qty          int64
	Side         string
	OrderID      string
}

type comboTradingInfoPayload struct {
	MultiLegInfo json.RawMessage `json:"multi_leg_info"`
	Price        string          `json:"price"`
	Qty          string          `json:"qty"`
	Side         string          `json:"side"`
	OrderID      string          `json:"order_id,omitempty"`
}

// MarginPreview is one margin change line in a combo trading preview.
type MarginPreview struct {
	Name     string  `json:"name"`
	IncValue Decimal `json:"inc_value"`
}

// ComboTradingInfo is the buying-power and margin preview for a combo order.
type ComboTradingInfo struct {
	OptionBuyingPower   Decimal         `json:"option_buying_power"`
	BuyingPowerDecrease Decimal         `json:"buying_power_decrease"`
	MarginPreviews      []MarginPreview `json:"margin_previews,omitempty"`
}

type comboTradingInfoResponse struct {
	Status       string           `json:"s"`
	ErrorCode    int              `json:"errcode"`
	ErrorMessage string           `json:"errmsg"`
	Data         ComboTradingInfo `json:"d"`
}

// GetComboTradingInfo previews buying power and margin for a combo options order.
func (s *TradeService) GetComboTradingInfo(ctx context.Context, req ComboTradingInfoRequest) (*ComboTradingInfo, error) {
	opts := client.CallOpts{
		Body:       newComboTradingInfoPayload(req),
		PathParams: map[string]string{"acc_id": req.Account},
	}
	var resp comboTradingInfoResponse
	if err := s.client.Call(ctx, endpointComboInfo, opts, &resp); err != nil {
		return nil, fmt.Errorf("get combo trading info: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

func newComboTradingInfoPayload(req ComboTradingInfoRequest) comboTradingInfoPayload {
	return comboTradingInfoPayload{
		MultiLegInfo: req.MultiLegInfo,
		Price:        req.Price,
		Qty:          strconv.FormatInt(req.Qty, qtyFormatBase),
		Side:         req.Side,
		OrderID:      strings.TrimSpace(req.OrderID),
	}
}

// GetTradingInfo returns maximum tradable quantities for a security.
func (s *TradeService) GetTradingInfo(ctx context.Context, req TradingInfoRequest) (*TradingInfo, error) {
	opts := client.CallOpts{
		PathParams: map[string]string{"acc_id": req.Account},
		Params:     newTradingInfoParams(req),
	}
	var resp tradingInfoResponse
	if err := s.client.Call(ctx, endpointAccountInfo, opts, &resp); err != nil {
		return nil, fmt.Errorf("get trading info: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// OrderFeeItem is one line in an order fee breakdown.
type OrderFeeItem struct {
	Type   string `json:"type"`
	Amount string `json:"amount"`
}

// OrderFees is the fee summary for a single order.
type OrderFees struct {
	OrderID  string         `json:"order_id"`
	Currency string         `json:"currency"`
	TotalFee string         `json:"total_fee"`
	Fees     []OrderFeeItem `json:"fees"`
}

type orderFeesResponse struct {
	Status       string    `json:"s"`
	ErrorCode    int       `json:"errcode"`
	ErrorMessage string    `json:"errmsg"`
	Data         OrderFees `json:"d"`
}

// GetOrderFees returns fee details for an order. See Open API get-order-fees.
func (s *TradeService) GetOrderFees(ctx context.Context, account, orderID string) (*OrderFees, error) {
	opts := client.CallOpts{
		PathParams: map[string]string{"acc_id": account, "order_id": orderID},
	}
	var resp orderFeesResponse
	if err := s.client.Call(ctx, endpointOrderFees, opts, &resp); err != nil {
		return nil, fmt.Errorf("get order fees: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// MarginRatio is margin and short-selling data for one symbol.
type MarginRatio struct {
	Code            string `json:"code"`
	IsLongPermit    bool   `json:"is_long_permit"`
	IsShortPermit   bool   `json:"is_short_permit"`
	ShortPoolRemain string `json:"short_pool_remain"`
	ShortFeeRate    string `json:"short_fee_rate"`
	AlertLongRatio  string `json:"alert_long_ratio"`
	AlertShortRatio string `json:"alert_short_ratio"`
	IMLongRatio     string `json:"im_long_ratio"`
	IMShortRatio    string `json:"im_short_ratio"`
	MCMLongRatio    string `json:"mcm_long_ratio"`
	MCMShortRatio   string `json:"mcm_short_ratio"`
	MMLongRatio     string `json:"mm_long_ratio"`
	MMShortRatio    string `json:"mm_short_ratio"`
}

type marginRatioResponse struct {
	Status       string `json:"s"`
	ErrorCode    int    `json:"errcode"`
	ErrorMessage string `json:"errmsg"`
	Data         struct {
		MarginRatios []MarginRatio `json:"margin_ratios"`
	} `json:"d"`
}

// MarginRatioRequest queries margin data for up to 10 symbols.
type MarginRatioRequest struct {
	SecurityFirm string
	Codes        string // comma-separated MARKET.CODE
}

// GetMarginRatio returns margin ratios for the requested symbols.
func (s *TradeService) GetMarginRatio(ctx context.Context, req MarginRatioRequest) ([]MarginRatio, error) {
	params := url.Values{
		"security_firm": {strings.TrimSpace(req.SecurityFirm)},
		"codes":         {strings.TrimSpace(req.Codes)},
	}
	var resp marginRatioResponse
	if err := s.client.Call(ctx, endpointMarginRatio, client.CallOpts{Params: params}, &resp); err != nil {
		return nil, fmt.Errorf("get margin ratio: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return resp.Data.MarginRatios, nil
}

// CashLog is one account cash movement record.
type CashLog struct {
	TransactionName string `json:"transaction_name"`
	CreatedTime     string `json:"created_time"`
	CashChange      string `json:"cash_change"`
	Balance         string `json:"balance"`
	Symbol          string `json:"symbol"`
	StockName       string `json:"stock_name"`
}

// CashLogsRequest filters paginated cash logs (times in microseconds).
type CashLogsRequest struct {
	Account   string
	BeginTime int64
	EndTime   int64
	Direction string // IN, OUT, or empty
	Code      string
	PageFlag  string
	PageSize  int
}

// CashLogsPage is one page of cash logs.
type CashLogsPage struct {
	CashLogs  []CashLog `json:"cash_logs"`
	PageFlag  string    `json:"page_flag"`
	Completed bool      `json:"completed"`
}

type cashLogsResponse struct {
	Status       string       `json:"s"`
	ErrorCode    int          `json:"errcode"`
	ErrorMessage string       `json:"errmsg"`
	Data         CashLogsPage `json:"d"`
}

// ListCashLogs fetches one page of cash logs.
func (s *TradeService) ListCashLogs(ctx context.Context, req CashLogsRequest) (*CashLogsPage, error) {
	params := url.Values{
		"begin_time": {strconv.FormatInt(req.BeginTime, 10)},
		"end_time":   {strconv.FormatInt(req.EndTime, 10)},
	}
	if dir := strings.TrimSpace(req.Direction); dir != "" {
		params.Set("direction", dir)
	}
	if code := strings.TrimSpace(req.Code); code != "" {
		params.Set("code", code)
	}
	if flag := strings.TrimSpace(req.PageFlag); flag != "" {
		params.Set("page_flag", flag)
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = defaultCashLogsPageSize
	}
	if pageSize > maxCashLogsPageSize {
		pageSize = maxCashLogsPageSize
	}
	params.Set("page_size", strconv.Itoa(pageSize))

	opts := client.CallOpts{
		PathParams: map[string]string{"acc_id": req.Account},
		Params:     params,
	}
	var resp cashLogsResponse
	if err := s.client.Call(ctx, endpointAccountCashLogs, opts, &resp); err != nil {
		return nil, fmt.Errorf("list cash logs: %w", err)
	}
	if err := checkAccountAPIStatus(resp.Status, resp.ErrorCode, resp.ErrorMessage); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

func checkAccountAPIStatus(status string, code int, message string) error {
	if status == accountAPIStatusOK {
		return nil
	}
	return fmt.Errorf("account API error %d: %s", code, message)
}

// --- Helpers ---

// accountParams builds a url.Values containing the account parameter.
func accountParams(account string) url.Values {
	params := url.Values{}
	params.Set("account", account)
	return params
}

func newPlaceOrderPayload(req PlaceOrderRequest) placeOrderPayload {
	payload := placeOrderPayload{
		ClientRequestID: req.ClientRequestID,
		Code:            req.Code, Side: req.Side, OrderType: req.OrderType,
		Qty: quantityString(req.QtyText, req.Qty), Price: req.Price,
		TimeInForce: req.TimeInForce, LotType: req.LotType, Remark: req.Remark,
		Session: req.Session, AuxPrice: req.AuxPrice, OrderClass: req.OrderClass,
		MultiLegInfo: req.MultiLegInfo, SubAccountID: req.SubAccountID,
		PositionID: req.PositionID, ExpireTime: req.ExpireTime,
		TrailType: req.TrailType, TrailValue: req.TrailValue, TrailSpread: req.TrailSpread,
		PositionOpenType: req.PositionOpenType, AlgoInfo: req.AlgoInfo,
	}
	return payload
}

func quantityString(text string, fallback int64) string {
	if len(text) > 0 {
		return text
	}
	return strconv.FormatInt(fallback, qtyFormatBase)
}

func newModifyOrderPayload(req ModifyOrderRequest) modifyOrderPayload {
	payload := modifyOrderPayload{
		ClientRequestID: req.ClientRequestID,
		Exchange:        req.Exchange,
		Qty:             quantityString(req.QtyText, req.Qty),
		TrailType:       req.TrailType,
		TrailValue:      req.TrailValue,
		TrailSpread:     req.TrailSpread,
		AlgoInfo:        req.AlgoInfo,
	}
	payload.Price = req.Price
	payload.AuxPrice = req.AuxPrice
	return payload
}

func newOrderConfirmPayload(req OrderConfirmRequest) orderConfirmPayload {
	return orderConfirmPayload{
		ConfirmID: req.ConfirmID,
		Exchange:  req.Exchange,
	}
}

func newOrderDetailsPayload(req OrderDetailsRequest) orderDetailsPayload {
	return orderDetailsPayload{
		OrderIDs: req.OrderIDs,
		Exchange: strings.ToUpper(strings.TrimSpace(req.Exchange)),
	}
}

func newOpenOrdersParams(req OpenOrdersRequest, pageFlag string) url.Values {
	return newPagedMarketParams(req.Market, req.PageSize, pageFlag)
}

func newPagedMarketParams(market string, pageSize int, pageFlag string) url.Values {
	params := url.Values{
		"trd_market": {normalizeTradingMarket(market)},
	}
	if len(pageFlag) > 0 {
		params.Set("page_flag", pageFlag)
	}
	if pageSize >= minPageSize && pageSize <= maxPageSize {
		params.Set("page_size", strconv.Itoa(pageSize))
	}
	return params
}

func newHistoryOrdersParams(req HistoryOrdersRequest, pageFlag string) url.Values {
	return newHistoryQueryParams(req.Market, req.Start, req.End, req.Symbol, req.PageSize, pageFlag)
}

func newHistoryDealsParams(req HistoryDealsRequest, pageFlag string) url.Values {
	return newHistoryQueryParams(req.Market, req.Start, req.End, req.Symbol, req.PageSize, pageFlag)
}

func newHistoryQueryParams(market string, start int64, end int64, symbol string, pageSize int, pageFlag string) url.Values {
	params := url.Values{
		"trd_market": {normalizeTradingMarket(market)},
	}
	addInt64Param(params, "start", start)
	addInt64Param(params, "end", end)
	if len(strings.TrimSpace(symbol)) > 0 {
		params.Set("code", strings.TrimSpace(symbol))
	}
	if len(pageFlag) > 0 {
		params.Set("page_flag", pageFlag)
	}
	if pageSize >= minPageSize && pageSize <= maxPageSize {
		params.Set("page_size", strconv.Itoa(pageSize))
	}
	return params
}

func addInt64Param(params url.Values, key string, value int64) {
	if value > 0 {
		params.Set(key, strconv.FormatInt(value, qtyFormatBase))
	}
}

func normalizeTradingMarket(market string) string {
	value := strings.ToUpper(strings.TrimSpace(market))
	if len(value) == 0 {
		return DefaultTradingMarket
	}
	return value
}

func newTradingInfoParams(req TradingInfoRequest) url.Values {
	params := url.Values{
		"code":       {req.Code},
		"order_type": {req.OrderType},
	}
	if len(strings.TrimSpace(req.Price)) > 0 {
		params.Set("price", strings.TrimSpace(req.Price))
	}
	if len(req.OrderID) > 0 {
		params.Set("order_id", req.OrderID)
	}
	if len(strings.TrimSpace(req.SubAccountID)) > 0 {
		params.Set("sub_acc_id", strings.TrimSpace(req.SubAccountID))
	}
	if len(strings.TrimSpace(req.PositionID)) > 0 {
		params.Set("position_id", strings.TrimSpace(req.PositionID))
	}
	if len(strings.TrimSpace(req.Session)) > 0 {
		params.Set("session", strings.TrimSpace(req.Session))
	}
	return params
}

func newPlacedOrder(req PlaceOrderRequest, orderID string) *Order {
	price, _ := strconv.ParseFloat(req.Price, bitSize64)
	return &Order{
		OrderID:   orderID,
		Symbol:    req.Code,
		Side:      req.Side,
		Type:      req.OrderType,
		Price:     price,
		Qty:       req.Qty,
		qtyText:   req.QtyText,
		priceText: req.Price,
	}
}

func newModifiedOrder(orderID string, req ModifyOrderRequest, responseOrderID string) *Order {
	if len(responseOrderID) > 0 {
		orderID = responseOrderID
	}
	price, _ := strconv.ParseFloat(req.Price, bitSize64)
	return &Order{
		OrderID:   orderID,
		Type:      orderTypeModified,
		Price:     price,
		Qty:       req.Qty,
		qtyText:   req.QtyText,
		priceText: req.Price,
	}
}
