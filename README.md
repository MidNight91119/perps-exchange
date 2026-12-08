# Perpetual Futures Exchange (Go)

I’m building a perpetual futures exchange in Go. The current prototype accepts limit orders, reserves the required margin and keeps bids and asks ordered by price. Matching, funding and liquidation are later milestones. The sections below describe the design and the roadmap tracks what works today.

## The problem

A perpetual future ("perp") is a contract that tracks an asset's price and never expires. You can go long or
short with leverage. That makes the exchange responsible for three things that must never go wrong:

- **Matching:** who trades with whom, at what price, in what order.
- **Risk:** a trader can't lose more than the collateral they put up, so the exchange locks margin before a
  trade and liquidates a position before its losses exceed it.
- **Price tethering:** with no expiry, the perp's price can drift from spot. Funding payments between longs and
  shorts pull it back.

## Architecture

```mermaid
flowchart LR
    U[Trader] -->|POST /api/orders| API[HTTP API<br/>net/http]
    API --> ME[Matching engine<br/>price-time priority]
    ME --> OB[(Order book<br/>bids high→low<br/>asks low→high)]
    ME --> R[Risk: margin,<br/>positions, PnL]
    IDX[Binance index price] --> MP[Mark price]
    MP --> R
    MP --> F[Funding]
    R --> L[Liquidation]
    L --> INS[(Insurance fund)]
```

| route | purpose |
| --- | --- |
| `POST /api/users` | create a user with a starting balance |
| `GET /api/users/{userId}/balance` | available and locked collateral |
| `GET /api/users/{userId}/positions` | open positions, entry price, PnL, liquidation price |
| `POST /api/orders` | limit or market order, with leverage and post-only |
| `GET /api/orderbook/{symbol}` | resting bids and asks |
| `POST /api/mark-price` | update the mark price (triggers liquidation checks) |
| `POST /api/funding` | apply a funding payment |
| `GET /api/insurance-fund/{symbol}` | insurance fund balance |
| `GET /api/adl-events` | auto-deleveraging events |

## Design decisions

**Price-time priority.** An incoming long matches the cheapest ask first; a short matches the highest bid
first. At the same price, the oldest order fills first. This is what makes an exchange fair and predictable.

**Margin is locked before matching, not after.** Required margin is `notional / leverage`. The order is rejected
before it touches the book if the user can't cover it, and any excess is released when the fill happens at a
better price than the order asked for.

**Liquidate on mark price, not last trade.** One trader can move the last traded price with a small order. The
mark price follows an external index (Binance), so nobody can force another trader's liquidation by printing
one bad trade.

**Funding keeps the perp near spot.** When funding is positive, longs pay shorts; when negative, shorts pay
longs. The payment can itself push a trader below maintenance margin, so funding runs the liquidation check.

**One lock around the book.** Matching is a critical section: an order is checked, matched and settled
under one mutex, so two orders can't fill against the same resting quantity.

**Money as float64, compared to 8 decimals.** Perp math (PnL, funding, liquidation prices) is fractional;
the contract tests compare to 8 decimal places. Moving to fixed-point integers is on the roadmap.

## Run it

```bash
go run .                 # listens on :3000
bun install && bun run test   # black-box contract suite in tests/, runs against :3000
```

[Project notes on Ayush Bhagwat’s portfolio](https://ayushbhagwat.com/projects/perps-exchange)

## Roadmap

- [x] v0: users, balances, order book, resting limit orders with margin locked
- [ ] v1: matching: limit and market orders, partial fills, post-only, margin used and released
- [ ] v2: positions from fills, average entry price, unrealized PnL, position flip with realized PnL
- [ ] v3: funding, mark price from a live Binance index, mark-price liquidation
- [ ] v4: insurance fund, auto-deleveraging
- [ ] Next: fixed-point money, Postgres persistence, WebSocket market data
