package main

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"trade/internal/config"
	"trade/internal/llm"
	"trade/internal/news"
	"trade/internal/paper"
	"trade/internal/storage"
)

type fakeNews struct {
	articles []news.Article
}

func (f fakeNews) Search(context.Context, news.SearchOptions) ([]news.Article, error) {
	return f.articles, nil
}

type fakeRecommender struct {
	raw             string
	recommendations []llm.Recommendation
	err             error
}

func (f fakeRecommender) Recommend(context.Context, llm.PromptContext) (string, []llm.Recommendation, error) {
	return f.raw, f.recommendations, f.err
}

func TestCycleExecutesLLMBuy(t *testing.T) {
	db, store := newTestStore(t)
	if err := store.InsertMarketTradeEvents([]storage.MarketTradeEvent{
		{ReceivedAt: 1, SourceAt: 1, Symbol: "TSLA", Price: 10, Volume: 3},
	}); err != nil {
		t.Fatalf("InsertMarketTradeEvents returned error: %v", err)
	}

	trader := newTestApp(store, paper.NewPositions(map[string]paper.Position{"TSLA": {Quantity: 1}}, 100), fakeRecommender{
		raw: `{"recommendations":[{"symbol":"TSLA","action":"BUY","principal":50,"confidence":0.8,"reason":"positive news"}]}`,
		recommendations: []llm.Recommendation{
			{Symbol: "TSLA", Action: "BUY", Principal: 50, Confidence: 0.8, Reason: "positive news"},
		},
	})

	if err := trader.cycle(context.Background(), time.Unix(100, 0)); err != nil {
		t.Fatalf("cycle returned error: %v", err)
	}

	position, _ := trader.positions.Get("TSLA")
	if position.Quantity != 6 || trader.positions.Cash != 50 {
		t.Fatalf("unexpected position after buy: position=%+v cash=%f", position, trader.positions.Cash)
	}
	assertCounts(t, db, 1, 1, 1)
}

func TestCycleCapsLLMSellAtHeldQuantity(t *testing.T) {
	db, store := newTestStore(t)
	positions := paper.NewPositions(map[string]paper.Position{"TSLA": {Quantity: 2, Price: 10}}, 0)
	trader := newTestApp(store, positions, fakeRecommender{
		raw: `{"recommendations":[{"symbol":"TSLA","action":"SELL","principal":1000,"confidence":0.6,"reason":"risk off"}]}`,
		recommendations: []llm.Recommendation{
			{Symbol: "TSLA", Action: "SELL", Principal: 1000, Confidence: 0.6, Reason: "risk off"},
		},
	})

	if err := trader.cycle(context.Background(), time.Unix(100, 0)); err != nil {
		t.Fatalf("cycle returned error: %v", err)
	}

	position, _ := trader.positions.Get("TSLA")
	if position.Quantity != 0 || trader.positions.Cash != 20 {
		t.Fatalf("unexpected position after sell: position=%+v cash=%f", position, trader.positions.Cash)
	}

	var principal float32
	if err := db.QueryRow(`SELECT principal FROM paper_trades LIMIT 1;`).Scan(&principal); err != nil {
		t.Fatalf("query paper_trades returned error: %v", err)
	}
	if principal != 20 {
		t.Fatalf("expected capped principal 20, got %f", principal)
	}
	assertCounts(t, db, 1, 1, 1)
}

func TestCycleSkipsRecommendationWithoutCurrentPrice(t *testing.T) {
	db, store := newTestStore(t)
	trader := newTestApp(store, paper.NewPositions(map[string]paper.Position{"TSLA": {Quantity: 1}}, 100), fakeRecommender{
		raw: `{"recommendations":[{"symbol":"TSLA","action":"BUY","principal":50,"confidence":0.8,"reason":"positive news"}]}`,
		recommendations: []llm.Recommendation{
			{Symbol: "TSLA", Action: "BUY", Principal: 50, Confidence: 0.8, Reason: "positive news"},
		},
	})

	if err := trader.cycle(context.Background(), time.Unix(100, 0)); err != nil {
		t.Fatalf("cycle returned error: %v", err)
	}

	position, _ := trader.positions.Get("TSLA")
	if position.Quantity != 1 || trader.positions.Cash != 100 {
		t.Fatalf("unexpected position after skipped buy: position=%+v cash=%f", position, trader.positions.Cash)
	}
	assertCounts(t, db, 1, 1, 0)
}

func newTestApp(store *storage.Store, positions *paper.Positions, recommender fakeRecommender) *app {
	return newApp(
		config.Config{
			Symbols:           []string{"TSLA"},
			NewsQueryMap:      map[string]string{"TSLA": "Tesla OR TSLA"},
			NewsLookback:      24 * time.Hour,
			NewsPageSize:      5,
			BedrockModelID:    "test-model",
			PaperStartingCash: 100,
		},
		store,
		positions,
		fakeNews{articles: []news.Article{
			{
				Source:      "Example",
				Title:       "Tesla update",
				Description: "News",
				URL:         "https://example.test/tesla",
				PublishedAt: time.Unix(50, 0),
				Content:     "Article content",
			},
		}},
		recommender,
	)
}

func newTestStore(t *testing.T) (*sql.DB, *storage.Store) {
	t.Helper()

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open returned error: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	store := storage.New(db)
	if err := store.EnsureSchema(); err != nil {
		t.Fatalf("EnsureSchema returned error: %v", err)
	}
	return db, store
}

func assertCounts(t *testing.T, db *sql.DB, decisions int, recommendations int, trades int) {
	t.Helper()

	for table, want := range map[string]int{
		"llm_decisions":       decisions,
		"llm_recommendations": recommendations,
		"paper_trades":        trades,
	} {
		var got int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&got); err != nil {
			t.Fatalf("query %s returned error: %v", table, err)
		}
		if got != want {
			t.Fatalf("expected %s count %d, got %d", table, want, got)
		}
	}
}
