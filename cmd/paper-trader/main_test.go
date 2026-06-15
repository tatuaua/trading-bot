package main

import (
	"database/sql"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"trade/internal/config"
	"trade/internal/paper"
	"trade/internal/storage"
	"trade/internal/strategy"
)

func TestPaperTraderProcessesStoredEventsIntoRuntimeCandle(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open returned error: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	store := storage.New(db)
	if err := store.EnsureSchema(); err != nil {
		t.Fatalf("EnsureSchema returned error: %v", err)
	}

	if err := store.InsertMarketTradeEvents([]storage.MarketTradeEvent{
		{ReceivedAt: 1, SourceAt: 10, Symbol: "AAPL", Price: 10, Volume: 5},
	}); err != nil {
		t.Fatalf("InsertMarketTradeEvents returned error: %v", err)
	}

	activeStrategies, err := strategy.SelectActive([]strategy.Name{strategy.VolumeDelta})
	if err != nil {
		t.Fatalf("SelectActive returned error: %v", err)
	}

	trader := newApp(
		config.Config{
			Symbols:             []string{"AAPL"},
			CandleInterval:      500 * time.Millisecond,
			CandleRollingWindow: 2,
		},
		store,
		paper.NewPositions(map[string]paper.Position{"AAPL": {Quantity: 100}}, 1000),
		activeStrategies,
	)

	if err := trader.processNewEvents(); err != nil {
		t.Fatalf("processNewEvents returned error: %v", err)
	}

	if trader.state["AAPL"].price != 10 || trader.state["AAPL"].volume != 5 {
		t.Fatalf("unexpected runtime state before candle: %+v", trader.state["AAPL"])
	}

	if err := trader.candle(); err != nil {
		t.Fatalf("candle returned error: %v", err)
	}

	candles := trader.state["AAPL"].candles
	if len(candles) != 1 {
		t.Fatalf("expected 1 candle, got %d", len(candles))
	}
	if candles[0].Delta != 10 || candles[0].Volume != 5 {
		t.Fatalf("unexpected candle: %+v", candles[0])
	}
}
