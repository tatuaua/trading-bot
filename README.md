# Trading bot

A small Go paper-trading sandbox split into three applications:

- `market-listener` streams Finnhub websocket trades and stores normalized trade events in SQLite.
- `paper-trader` tails those stored events, builds runtime candles in memory, evaluates strategies, and writes simulated paper trades.
- `llm-trader` periodically fetches NewsAPI articles, sends news/positions/market context to AWS Bedrock, and applies validated paper position updates.

This is a paper-trading/demo project. It does not place real broker orders.

## Features

- Streams live trades over Finnhub WebSocket.
- Stores parsed trade events in `market_trade_events`.
- Reconstructs short rolling candles in memory inside the paper trader.
- Tracks a demo paper portfolio across a configured symbol list.
- Renders a live terminal dashboard with price, price delta, volume delta, quantity, cash, and portfolio P/L.
- Stores executed simulated trades in `paper_trades`, including the strategy that generated each trade.
- Persists paper positions and a processing cursor so the paper trader can resume.
- Supports switching strategies or running several strategies at once.
- Supports a separate Bedrock-backed LLM trading loop with NewsAPI context and persisted LLM decisions.

## Setup

Create a `.env` file with your Finnhub API token:

```env
FINNHUB_TOKEN=your_token_here
```

Optional configuration:

```env
DB_PATH=demo.db
SYMBOLS=AAPL,MSFT,GOOG,AMZN,NVDA,META,TSLA,AVGO,BRK.B,JPM,SPCX
CANDLE_INTERVAL_MS=500
CANDLE_ROLLING_WINDOW=100
ACTIVE_STRATEGIES=volume-delta
PAPER_STARTING_CASH=100000
NEWSAPI_KEY=your_newsapi_key
AWS_REGION=us-east-1
BEDROCK_MODEL_ID=anthropic.claude-3-5-sonnet-20240620-v1:0
LLM_TRADER_ENABLED=false
LLM_INTERVAL_MINUTES=15
NEWS_QUERY_MAP=TSLA:Tesla OR TSLA,AAPL:Apple OR AAPL
NEWS_LOOKBACK_HOURS=24
NEWS_PAGE_SIZE=20
```

Install dependencies:

```powershell
go mod download
```

## Running

Start the market data listener in one terminal:

```powershell
go run ./cmd/market-listener
```

Start the paper trader in another terminal:

```powershell
go run ./cmd/paper-trader
```

Start the LLM trader in another terminal:

```powershell
go run ./cmd/llm-trader
```

Build everything:

```powershell
go build ./...
```

Run tests:

```powershell
go test ./...
```

## Strategies

The paper trader builds candles every `CANDLE_INTERVAL_MS` and evaluates configured strategies for each symbol.

The available strategies are:

- `volume-delta`: follows the previous default behavior and trades with about `1%` of current portfolio value.
- `momentum`: follows positive or negative price movement when candle volume is increasing, using about `0.5%` of current portfolio value.
- `mean-reversion`: trades opposite the rolling average delta signal when volume is above average, using about `0.5%` of current portfolio value.

Configure one or more strategies with:

```env
ACTIVE_STRATEGIES=volume-delta,momentum,mean-reversion
```

Each strategy is evaluated independently for every candle. When multiple strategies produce signals for the same symbol, each strategy can place its own simulated trade.

Buy/sell quantity is calculated from:

```text
quantity = principal / current_price
```

## LLM trader

The LLM trader is independent from the candle strategies. It uses the same `paper_positions`, `paper_trades`, and cash state as `paper-trader`, but tracks its own market event cursor.

Every `LLM_INTERVAL_MINUTES`, it:

- Updates current prices from stored Finnhub market events.
- Fetches recent NewsAPI `/v2/everything` articles for each configured symbol query.
- Sends cash, positions, current prices, recent market summary, recent trades, and article snippets to AWS Bedrock Converse.
- Parses the JSON recommendation response and validates symbols/actions/principals before execution.
- Executes valid `BUY` and `SELL` recommendations as paper trades with strategy `llm-news`.
- Persists the raw LLM response and each recommendation for inspection.

The Bedrock system prompt uses affirmative instructions only. Application validation handles malformed JSON, unsupported actions, unknown symbols, missing prices, and executable cash/holding limits.

## Data stored

The apps create these SQLite tables in `demo.db`.

### `market_trade_events`

Stores one normalized row per parsed Finnhub trade:

```text
id, received_at, source_at, symbol, price, volume
```

The listener does not store raw websocket JSON and does not persist candles.

### `paper_trades`

Stores each executed simulated trade:

```text
id, symbol, side, strategy, timestamp, price, quantity, principal, reason, cash_after, portfolio_value_after
```

### `paper_positions`

Stores the latest paper portfolio snapshot:

```text
symbol, quantity, price, updated_at
```

### `app_state`

Stores small app state values such as the paper trader cursor and paper cash balance:

```text
key, value
```

### `llm_decisions`

Stores one row per Bedrock recommendation cycle:

```text
id, timestamp, model_id, context_summary, raw_response, parse_status, error_text
```

### `llm_recommendations`

Stores each parsed recommendation from a decision:

```text
id, decision_id, symbol, action, principal, confidence, reason, executed, trade_id
```

## Inspecting trades

You can inspect the paper trade ledger with SQLite:

```sql
SELECT
  datetime(timestamp, 'unixepoch') AS time,
  symbol,
  side,
  strategy,
  price,
  quantity,
  principal,
  reason,
  portfolio_value_after
FROM paper_trades
ORDER BY timestamp DESC
LIMIT 20;
```

## Notes

- Candles are derived in memory by `paper-trader`; there is no `candles` table.
- The listener only persists parsed trade events.
- `demo.db` is local runtime state and can be deleted if you want a fresh run.
