package storage

import (
	"database/sql"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"

	"trade/internal/paper"
)

func TestMarketTradeEventsCursor(t *testing.T) {
	store := newTestStore(t)

	err := store.InsertMarketTradeEvents([]MarketTradeEvent{
		{ReceivedAt: 1, SourceAt: 10, Symbol: "AAPL", Price: 100, Volume: 2},
		{ReceivedAt: 2, SourceAt: 20, Symbol: "MSFT", Price: 200, Volume: 3},
	})
	if err != nil {
		t.Fatalf("InsertMarketTradeEvents returned error: %v", err)
	}

	events, err := store.ListMarketTradeEventsAfter(0, 10)
	if err != nil {
		t.Fatalf("ListMarketTradeEventsAfter returned error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}

	events, err = store.ListMarketTradeEventsAfter(events[0].ID, 10)
	if err != nil {
		t.Fatalf("ListMarketTradeEventsAfter returned error: %v", err)
	}
	if len(events) != 1 || events[0].Symbol != "MSFT" {
		t.Fatalf("unexpected cursor result: %+v", events)
	}
}

func TestPaperPositionsRoundTrip(t *testing.T) {
	store := newTestStore(t)

	err := store.SavePaperPositions(map[string]paper.Position{
		"AAPL": {Price: 100, Quantity: 3},
	}, 42, "cash", 123)
	if err != nil {
		t.Fatalf("SavePaperPositions returned error: %v", err)
	}

	positions, cash, ok, err := store.LoadPaperPositions("cash")
	if err != nil {
		t.Fatalf("LoadPaperPositions returned error: %v", err)
	}
	if !ok {
		t.Fatal("expected saved positions")
	}
	if cash != 42 || positions["AAPL"].Quantity != 3 || positions["AAPL"].Price != 100 {
		t.Fatalf("unexpected snapshot: positions=%+v cash=%f", positions, cash)
	}
}

func TestAppStateInt64RoundTrip(t *testing.T) {
	store := newTestStore(t)

	if got, err := store.GetAppStateInt64("cursor"); err != nil || got != 0 {
		t.Fatalf("empty state = %d, %v; want 0, nil", got, err)
	}

	if err := store.SetAppStateInt64("cursor", 99); err != nil {
		t.Fatalf("SetAppStateInt64 returned error: %v", err)
	}

	got, err := store.GetAppStateInt64("cursor")
	if err != nil {
		t.Fatalf("GetAppStateInt64 returned error: %v", err)
	}
	if got != 99 {
		t.Fatalf("got %d, want 99", got)
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open returned error: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	store := New(db)
	if err := store.EnsureSchema(); err != nil {
		t.Fatalf("EnsureSchema returned error: %v", err)
	}
	return store
}
