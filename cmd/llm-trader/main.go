package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	_ "github.com/ncruces/go-sqlite3/driver"

	"trade/internal/config"
	"trade/internal/llm"
	"trade/internal/news"
	"trade/internal/paper"
	"trade/internal/storage"
)

const (
	cursorKey    = "llm_trader:last_market_trade_event_id"
	cashKey      = "paper_trader:cash"
	strategyName = "llm-news"
)

type newsSearcher interface {
	Search(context.Context, news.SearchOptions) ([]news.Article, error)
}

type recommender interface {
	Recommend(context.Context, llm.PromptContext) (string, []llm.Recommendation, error)
}

type symbolRuntime struct {
	price  float32
	volume float64
	events int
}

type app struct {
	cfg         config.Config
	store       *storage.Store
	positions   *paper.Positions
	newsClient  newsSearcher
	recommender recommender
	state       map[string]*symbolRuntime
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if !cfg.LLMTraderEnabled {
		log.Println("LLM_TRADER_ENABLED is false")
		return
	}
	if cfg.NewsAPIKey == "" {
		log.Fatal("NEWSAPI_KEY is not set")
	}
	if cfg.AWSRegion == "" {
		log.Fatal("AWS_REGION is not set")
	}
	if cfg.BedrockModelID == "" {
		log.Fatal("BEDROCK_MODEL_ID is not set")
	}

	db, err := sql.Open("sqlite3", cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	store := storage.New(db)
	if err := store.EnsureSchema(); err != nil {
		log.Fatal(err)
	}

	positions, err := loadPositions(store, cfg)
	if err != nil {
		log.Fatal(err)
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(context.Background(), awsconfig.WithRegion(cfg.AWSRegion))
	if err != nil {
		log.Fatal(err)
	}
	bedrock := bedrockruntime.NewFromConfig(awsCfg)

	trader := newApp(
		cfg,
		store,
		positions,
		news.NewClient(cfg.NewsAPIKey, nil),
		llm.NewBedrockClient(bedrock, cfg.BedrockModelID),
	)
	trader.run(context.Background())
}

func newApp(cfg config.Config, store *storage.Store, positions *paper.Positions, newsClient newsSearcher, recommender recommender) *app {
	state := make(map[string]*symbolRuntime, len(cfg.Symbols))
	for _, symbol := range cfg.Symbols {
		position, ok := positions.Get(symbol)
		if !ok {
			position = paper.Position{Quantity: 100}
			positions.Set(symbol, position)
		}
		state[symbol] = &symbolRuntime{price: position.Price}
	}

	return &app{
		cfg:         cfg,
		store:       store,
		positions:   positions,
		newsClient:  newsClient,
		recommender: recommender,
		state:       state,
	}
}

func loadPositions(store *storage.Store, cfg config.Config) (*paper.Positions, error) {
	snapshot, cash, ok, err := store.LoadPaperPositions(cashKey)
	if err != nil {
		return nil, err
	}
	if ok {
		return paper.NewPositions(snapshot, cash), nil
	}
	return paper.NewPositions(config.DefaultPortfolio(cfg.Symbols), cfg.PaperStartingCash), nil
}

func (a *app) run(ctx context.Context) {
	if err := a.cycle(ctx, time.Now()); err != nil {
		log.Printf("llm trader cycle failed: %v", err)
	}

	ticker := time.NewTicker(a.cfg.LLMInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := a.cycle(ctx, now); err != nil {
				log.Printf("llm trader cycle failed: %v", err)
			}
		}
	}
}

func (a *app) cycle(ctx context.Context, now time.Time) error {
	if err := a.processNewEvents(); err != nil {
		return err
	}

	promptContext, err := a.buildPromptContext(ctx, now)
	if err != nil {
		return err
	}

	rawResponse, recommendations, recommendErr := a.recommender.Recommend(ctx, promptContext)
	parseStatus := "ok"
	errorText := ""
	if recommendErr != nil {
		parseStatus = "error"
		errorText = recommendErr.Error()
	}

	decisionID, err := a.store.InsertLLMDecision(storage.LLMDecision{
		Timestamp:      now.Unix(),
		ModelID:        a.cfg.BedrockModelID,
		ContextSummary: llm.ContextSummary(promptContext),
		RawResponse:    rawResponse,
		ParseStatus:    parseStatus,
		ErrorText:      errorText,
	})
	if err != nil {
		return err
	}
	if recommendErr != nil {
		return recommendErr
	}

	valid, validationErrs := llm.ValidateRecommendations(recommendations, a.allowedSymbols())
	for _, validationErr := range validationErrs {
		log.Printf("skipping llm recommendation: %v", validationErr)
	}

	for _, recommendation := range valid {
		if err := a.applyRecommendation(decisionID, recommendation, now); err != nil {
			return err
		}
	}

	return a.store.SavePaperPositions(a.positions.Snapshot(), a.positions.Cash, cashKey, now.Unix())
}

func (a *app) processNewEvents() error {
	cursor, err := a.store.GetAppStateInt64(cursorKey)
	if err != nil {
		return err
	}

	lastID := cursor
	for {
		events, err := a.store.ListMarketTradeEventsAfter(lastID, 500)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			break
		}

		a.positions.Lock()
		for _, event := range events {
			lastID = event.ID
			runtime, ok := a.state[event.Symbol]
			if !ok {
				continue
			}
			runtime.price = event.Price
			runtime.volume += event.Volume
			runtime.events++

			position, ok := a.positions.Get(event.Symbol)
			if ok {
				position.Price = event.Price
				a.positions.Set(event.Symbol, position)
			}
		}
		a.positions.Unlock()

		if len(events) < 500 {
			break
		}
	}

	if lastID == cursor {
		return nil
	}
	return a.store.SetAppStateInt64(cursorKey, lastID)
}

func (a *app) buildPromptContext(ctx context.Context, now time.Time) (llm.PromptContext, error) {
	articles, err := a.fetchArticles(ctx, now)
	if err != nil {
		return llm.PromptContext{}, err
	}
	recentTrades, err := a.recentTrades()
	if err != nil {
		return llm.PromptContext{}, err
	}

	a.positions.Lock()
	defer a.positions.Unlock()

	positions := make([]llm.PortfolioPosition, 0, len(a.cfg.Symbols))
	summaries := make([]llm.MarketSummary, 0, len(a.cfg.Symbols))
	for _, symbol := range a.cfg.Symbols {
		position, _ := a.positions.Get(symbol)
		positions = append(positions, llm.PortfolioPosition{
			Symbol:   symbol,
			Quantity: position.Quantity,
			Price:    position.Price,
			Value:    position.Quantity * position.Price,
		})

		runtime := a.state[symbol]
		summaries = append(summaries, llm.MarketSummary{
			Symbol: symbol,
			Price:  runtime.price,
			Volume: runtime.volume,
			Events: runtime.events,
		})
	}

	return llm.PromptContext{
		GeneratedAt:     now.UTC(),
		Cash:            a.positions.Cash,
		PortfolioValue:  a.positions.PortfolioValue(),
		Positions:       positions,
		MarketSummaries: summaries,
		RecentTrades:    recentTrades,
		Articles:        articles,
	}, nil
}

func (a *app) fetchArticles(ctx context.Context, now time.Time) ([]llm.Article, error) {
	from := now.Add(-a.cfg.NewsLookback)
	var articles []llm.Article

	for _, symbol := range a.cfg.Symbols {
		query := strings.TrimSpace(a.cfg.NewsQueryMap[symbol])
		if query == "" {
			query = symbol
		}

		results, err := a.newsClient.Search(ctx, news.SearchOptions{
			Query:    query,
			From:     from,
			PageSize: a.cfg.NewsPageSize,
		})
		if err != nil {
			return nil, err
		}

		for _, article := range results {
			publishedAt := ""
			if !article.PublishedAt.IsZero() {
				publishedAt = article.PublishedAt.UTC().Format(time.RFC3339)
			}
			articles = append(articles, llm.Article{
				Symbol:      symbol,
				Source:      article.Source,
				Title:       article.Title,
				Description: article.Description,
				URL:         article.URL,
				PublishedAt: publishedAt,
				Content:     article.Content,
			})
		}
	}

	return articles, nil
}

func (a *app) recentTrades() ([]llm.RecentTrade, error) {
	trades, err := a.store.ListRecentPaperTrades(20)
	if err != nil {
		return nil, err
	}

	recent := make([]llm.RecentTrade, 0, len(trades))
	for _, trade := range trades {
		recent = append(recent, llm.RecentTrade{
			Symbol:              trade.Symbol,
			Side:                trade.Side,
			Strategy:            trade.Strategy,
			Timestamp:           trade.Timestamp,
			Price:               trade.Price,
			Quantity:            trade.Quantity,
			Principal:           trade.Principal,
			Reason:              trade.Reason,
			CashAfter:           trade.CashAfter,
			PortfolioValueAfter: trade.PortfolioValueAfter,
		})
	}
	return recent, nil
}

func (a *app) applyRecommendation(decisionID int64, recommendation llm.Recommendation, now time.Time) error {
	executed := false
	var tradeID int64

	if recommendation.Action == "BUY" || recommendation.Action == "SELL" {
		runtime := a.state[recommendation.Symbol]
		if runtime == nil || runtime.price <= 0 {
			return a.store.InsertLLMRecommendation(toStoredRecommendation(decisionID, recommendation, false, 0))
		}

		a.positions.Lock()
		position, ok := a.positions.Get(recommendation.Symbol)
		if ok {
			position.Price = runtime.price
			a.positions.Set(recommendation.Symbol, position)
		}

		var (
			trade  paper.Trade
			traded bool
		)
		switch recommendation.Action {
		case "BUY":
			principal := recommendation.Principal
			if principal > a.positions.Cash {
				principal = a.positions.Cash
			}
			trade, traded = a.positions.TryBuy(recommendation.Symbol, principal)
		case "SELL":
			trade, traded = a.positions.TrySell(recommendation.Symbol, recommendation.Principal)
		}

		if traded {
			trade.Strategy = strategyName
			id, err := a.store.InsertPaperTradeWithID(storage.PaperTrade{
				Symbol:              trade.Symbol,
				Side:                trade.Side,
				Strategy:            trade.Strategy,
				Timestamp:           now.Unix(),
				Price:               trade.Price,
				Quantity:            trade.Quantity,
				Principal:           trade.Principal,
				Reason:              fmt.Sprintf("llm confidence=%.2f reason=%s", recommendation.Confidence, recommendation.Reason),
				CashAfter:           a.positions.Cash,
				PortfolioValueAfter: a.positions.PortfolioValue(),
			})
			if err != nil {
				a.positions.Unlock()
				return err
			}
			tradeID = id
			executed = true
		}
		a.positions.Unlock()
	}

	return a.store.InsertLLMRecommendation(toStoredRecommendation(decisionID, recommendation, executed, tradeID))
}

func toStoredRecommendation(decisionID int64, recommendation llm.Recommendation, executed bool, tradeID int64) storage.LLMRecommendation {
	return storage.LLMRecommendation{
		DecisionID: decisionID,
		Symbol:     recommendation.Symbol,
		Action:     recommendation.Action,
		Principal:  recommendation.Principal,
		Confidence: recommendation.Confidence,
		Reason:     recommendation.Reason,
		Executed:   executed,
		TradeID:    tradeID,
	}
}

func (a *app) allowedSymbols() map[string]bool {
	allowed := make(map[string]bool, len(a.cfg.Symbols))
	for _, symbol := range a.cfg.Symbols {
		allowed[symbol] = true
	}
	return allowed
}
