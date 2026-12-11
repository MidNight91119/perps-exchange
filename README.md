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

![Architecture: trader to HTTP API to the matching engine and order book; fills feed risk; an outside index sets the mark price, which drives PnL, funding and liquidation; liquidation feeds the insurance fund and ADL](assets/architecture.svg)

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

![A market long of 10 walks the asks from the cheapest: 3 at 100, 4 at 102, 3 at 105, average 102.3](assets/order-book.svg)

**Margin is locked before matching, not after.** Required margin is `notional / leverage`. The order is rejected
before it touches the book if the user can't cover it, and any excess is released when the fill happens at a
better price than the order asked for.

![Order pipeline: post-only check, margin check, plan the fills, affordability at real prices, commit, then cancel or rest the remainder](assets/order-pipeline.svg)

**Liquidate on mark price, not last trade.** One trader can move the last traded price with a small order. The
mark price follows an external index (Binance), so nobody can force another trader's liquidation by printing
one bad trade.

![A 10x long from 100: deposit left at each price down to the 90.5 liquidation price and the 90 bankruptcy price](assets/liquidation.svg)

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

![Contract tests passing per milestone, from 3 at v0 to the ceiling of 24](assets/milestones.svg)

- [x] v0: users, balances, order book, resting limit orders with margin locked
- [ ] v1: matching: limit and market orders, partial fills, post-only, margin used and released
- [ ] v2: positions from fills, average entry price, unrealized PnL, position flip with realized PnL
- [ ] v3: funding, mark price from a live Binance index, mark-price liquidation
- [ ] v4: insurance fund, auto-deleveraging
- [ ] Next: fixed-point money, Postgres persistence, WebSocket market data
