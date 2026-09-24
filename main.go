// Perpetual futures exchange: HTTP API, order book, margin, positions, funding, liquidation.
//
// Run:   go run .          (listens on :3000)
// Test:  bun install && bun run test   (black-box contract suite in tests/, hits :3000)
//
// Roadmap (see README):
//   v0: users, balances, order book, resting limit orders with margin locked
//   v1: matching (limit + market), fills, partial fills, margin used/released, rejects
//   v2: positions from fills, average entry price, unrealized PnL, liquidation price, flip + realized PnL
//   v3: funding, mark price, mark-price-triggered liquidation
//   v4: insurance fund, ADL events

package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"sync"
)

// ---------- domain types (shapes match the test's interfaces) ----------

type Order struct {
	OrderID   string  `json:"orderId"`
	UserID    string  `json:"userId"`
	Symbol    string  `json:"symbol"`
	Side      string  `json:"side"` // "long" | "short"
	Type      string  `json:"type"` // "limit" | "market"
	Price     float64 `json:"price"`
	Quantity  float64 `json:"quantity"` // remaining resting quantity
	Leverage  float64 `json:"leverage"`
	LockedMgn float64 `json:"-"` // margin locked by this resting order
}

type Fill struct {
	Price        float64 `json:"price"`
	Quantity     float64 `json:"quantity"`
	MakerOrderID string  `json:"makerOrderId"`
	MakerUserID  string  `json:"makerUserId"`
	TakerUserID  string  `json:"takerUserId"`
}

type MarginChange struct {
	Locked   float64 `json:"locked"`
	Used     float64 `json:"used"`
	Released float64 `json:"released"`
}

type OrderResponse struct {
	OrderID           string       `json:"orderId,omitempty"`
	Status            string       `json:"status"` // resting|filled|partially_filled|cancelled|rejected
	Reason            string       `json:"reason,omitempty"`
	Fills             []Fill       `json:"fills"`
	RemainingQuantity float64      `json:"remainingQuantity"`
	CancelledQuantity float64      `json:"cancelledQuantity"`
	Margin            MarginChange `json:"margin"`
}

type BookLevel struct {
	OrderID  string  `json:"orderId"`
	UserID   string  `json:"userId"`
	Price    float64 `json:"price"`
	Quantity float64 `json:"quantity"`
}

type OrderBookResponse struct {
	Symbol string      `json:"symbol"`
	Bids   []BookLevel `json:"bids"`
	Asks   []BookLevel `json:"asks"`
}

type BalanceResponse struct {
	UserID           string  `json:"userId"`
	AvailableBalance float64 `json:"availableBalance"`
	LockedMargin     float64 `json:"lockedMargin"`
	TotalEquity      float64 `json:"totalEquity"`
	RealizedPnl      float64 `json:"realizedPnl"`
}

type Position struct {
	Symbol            string  `json:"symbol"`
	Side              string  `json:"side"`
	Quantity          float64 `json:"quantity"`
	AverageEntryPrice float64 `json:"averageEntryPrice"`
	Margin            float64 `json:"margin"`
	UnrealizedPnl     float64 `json:"unrealizedPnl"`
	LiquidationPrice  float64 `json:"liquidationPrice"`
}

type PositionsResponse struct {
	UserID    string     `json:"userId"`
	Positions []Position `json:"positions"`
}

type User struct {
	UserID           string
	AvailableBalance float64
	LockedMargin     float64
	RealizedPnl      float64
	Positions        map[string]*Position // keyed by symbol (v2)
}

// ---------- in-memory exchange state ----------

type OrderBook struct {
	Bids []*Order // resting long limit orders  (sort: price high -> low)
	Asks []*Order // resting short limit orders (sort: price low  -> high)
}

type Exchange struct {
	mu      sync.Mutex
	users   map[string]*User
	books   map[string]*OrderBook // keyed by symbol
	orderID int
}

func NewExchange() *Exchange {
	return &Exchange{
		users: map[string]*User{},
		books: map[string]*OrderBook{},
	}
}

func (e *Exchange) book(symbol string) *OrderBook {
	if e.books[symbol] == nil {
		e.books[symbol] = &OrderBook{}
	}
	return e.books[symbol]
}

func (e *Exchange) nextOrderID() string {
	e.orderID++
	return "order-" + strconv.Itoa(e.orderID)
}

var ex = NewExchange()

// ---------- request bodies ----------

type createUserReq struct {
	UserID         string  `json:"userId"`
	InitialBalance float64 `json:"initialBalance"`
}

type orderReq struct {
	UserID   string  `json:"userId"`
	Symbol   string  `json:"symbol"`
	Side     string  `json:"side"`
	Type     string  `json:"type"`
	Quantity float64 `json:"quantity"`
	Price    float64 `json:"price"`
	Leverage float64 `json:"leverage"`
	PostOnly bool    `json:"postOnly"`
}

// ---------- handlers ----------

// POST /api/reset  — wipe all state (the tests call this before each case)
func handleReset(w http.ResponseWriter, r *http.Request) {
	ex.mu.Lock()
	defer ex.mu.Unlock()
	ex.users = map[string]*User{}
	ex.books = map[string]*OrderBook{}
	ex.orderID = 0
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /api/users  — create a user with a starting balance
func handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad body"})
		return
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	ex.users[req.UserID] = &User{
		UserID:           req.UserID,
		AvailableBalance: req.InitialBalance,
		Positions:        map[string]*Position{},
	}
	writeJSON(w, http.StatusOK, map[string]string{"userId": req.UserID})
}

// GET /api/users/{userId}/balance
func handleBalance(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	ex.mu.Lock()
	defer ex.mu.Unlock()
	u := ex.users[userID]
	if u == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no user"})
		return
	}
	// TODO(v2): totalEquity should include unrealized PnL across open positions.
	writeJSON(w, http.StatusOK, BalanceResponse{
		UserID:           u.UserID,
		AvailableBalance: u.AvailableBalance,
		LockedMargin:     u.LockedMargin,
		TotalEquity:      u.AvailableBalance + u.LockedMargin,
		RealizedPnl:      u.RealizedPnl,
	})
}

// GET /api/orderbook/{symbol}
func handleOrderBook(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")
	ex.mu.Lock()
	defer ex.mu.Unlock()
	b := ex.book(symbol)

	bids := make([]BookLevel, 0, len(b.Bids))
	for _, o := range b.Bids {
		bids = append(bids, BookLevel{o.OrderID, o.UserID, o.Price, o.Quantity})
	}
	asks := make([]BookLevel, 0, len(b.Asks))
	for _, o := range b.Asks {
		asks = append(asks, BookLevel{o.OrderID, o.UserID, o.Price, o.Quantity})
	}
	writeJSON(w, http.StatusOK, OrderBookResponse{Symbol: symbol, Bids: bids, Asks: asks})
}

// POST /api/orders
func handleOrder(w http.ResponseWriter, r *http.Request) {
	var req orderReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad body"})
		return
	}
	if req.Leverage == 0 {
		req.Leverage = 1
	}

	ex.mu.Lock()
	defer ex.mu.Unlock()

	u := ex.users[req.UserID]
	if u == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no user"})
		return
	}
	b := ex.book(req.Symbol)

	// ============================================================
	// TODO(v1): MATCHING. Before resting, try to match against the
	// opposite side of the book:
	//   - incoming "long"  matches ASKS with askPrice <= req.Price (market: any)
	//   - incoming "short" matches BIDS with bidPrice >= req.Price (market: any)
	//   - best price first; on ties, oldest order first (price-time priority)
	//   - produce Fills, decrement maker resting quantity, handle PARTIAL fills
	//   - margin: lock req notional/leverage up front; after matching at the
	//     ACTUAL fill prices, compute margin.used, release the rest (margin.released)
	//   - if the user can't afford the required margin -> status "rejected",
	//     fills [], reason contains "margin", cancelledQuantity = req.Quantity
	//   - market order leftover that can't fill -> add to cancelledQuantity
	// Look at the test's "order margin edge cases" block for the exact numbers.
	// ============================================================

	// ---- v0 behaviour: no matching yet. Only REST limit orders. ----
	if req.Type == "market" {
		// TODO(v1): market orders need matching to do anything useful.
		writeJSON(w, http.StatusOK, OrderResponse{
			Status:            "rejected",
			Reason:            "market orders not implemented yet (v1)",
			Fills:             []Fill{},
			CancelledQuantity: req.Quantity,
			Margin:            MarginChange{},
		})
		return
	}

	notional := req.Price * req.Quantity
	required := notional / req.Leverage

	if u.AvailableBalance+1e-9 < required {
		writeJSON(w, http.StatusOK, OrderResponse{
			Status:            "rejected",
			Reason:            "insufficient margin",
			Fills:             []Fill{},
			CancelledQuantity: req.Quantity,
			Margin:            MarginChange{},
		})
		return
	}

	// lock margin and rest the order on the book
	u.AvailableBalance -= required
	u.LockedMargin += required

	o := &Order{
		OrderID:   ex.nextOrderID(),
		UserID:    req.UserID,
		Symbol:    req.Symbol,
		Side:      req.Side,
		Type:      req.Type,
		Price:     req.Price,
		Quantity:  req.Quantity,
		Leverage:  req.Leverage,
		LockedMgn: required,
	}
	if req.Side == "long" {
		b.Bids = append(b.Bids, o)
		sort.SliceStable(b.Bids, func(i, j int) bool { return b.Bids[i].Price > b.Bids[j].Price })
	} else {
		b.Asks = append(b.Asks, o)
		sort.SliceStable(b.Asks, func(i, j int) bool { return b.Asks[i].Price < b.Asks[j].Price })
	}

	writeJSON(w, http.StatusOK, OrderResponse{
		OrderID:           o.OrderID,
		Status:            "resting",
		Fills:             []Fill{},
		RemainingQuantity: req.Quantity,
		Margin:            MarginChange{Locked: required},
	})
}

// GET /api/users/{userId}/positions
func handlePositions(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	ex.mu.Lock()
	defer ex.mu.Unlock()
	u := ex.users[userID]
	if u == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no user"})
		return
	}
	// TODO(v2): build real positions from fills. Empty for now.
	positions := make([]Position, 0)
	for _, p := range u.Positions {
		positions = append(positions, *p)
	}
	writeJSON(w, http.StatusOK, PositionsResponse{UserID: userID, Positions: positions})
}

// POST /api/funding — TODO(v3)
func handleFunding(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"symbol": "", "rate": 0, "payments": []any{}, "liquidations": []any{},
	})
}

// POST /api/mark-price — TODO(v3)
func handleMarkPrice(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"symbol": "", "markPrice": 0, "liquidations": []any{},
	})
}

// GET /api/insurance-fund/{symbol} — TODO(v4)
func handleInsuranceFund(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"symbol": r.PathValue("symbol"), "balance": 0})
}

// GET /api/adl-events — TODO(v4)
func handleAdlEvents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"events": []any{}})
}

// ---------- wiring ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/reset", handleReset)
	mux.HandleFunc("POST /api/users", handleCreateUser)
	mux.HandleFunc("GET /api/users/{userId}/balance", handleBalance)
	mux.HandleFunc("GET /api/users/{userId}/positions", handlePositions)
	mux.HandleFunc("POST /api/orders", handleOrder)
	mux.HandleFunc("GET /api/orderbook/{symbol}", handleOrderBook)
	mux.HandleFunc("POST /api/funding", handleFunding)
	mux.HandleFunc("POST /api/mark-price", handleMarkPrice)
	mux.HandleFunc("GET /api/insurance-fund/{symbol}", handleInsuranceFund)
	mux.HandleFunc("GET /api/adl-events", handleAdlEvents)

	log.Println("perp-cex v0 listening on :3000")
	log.Fatal(http.ListenAndServe(":3000", mux))
}
