package main

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"trade/internal/config"
	"trade/internal/paper"
	"trade/internal/storage"
	"trade/internal/strategy"
)

const (
	cursorKey = "paper_trader:last_market_trade_event_id"
	cashKey   = "paper_trader:cash"
)

type candleSnapshot struct {
	Delta  float32
	Volume int
}

type symbolRuntime struct {
	price            float32
	lastPrice        float32
	volume           int
	lastVolume       int
	lastCandleVolume int
	hasLastCandle    bool
	candles          []candleSnapshot
}

type app struct {
	cfg           config.Config
	store         *storage.Store
	positions     *paper.Positions
	strategies    []strategy.Strategy
	symbols       []string
	state         map[string]*symbolRuntime
	initialValue  float32
	lastStatusLen int
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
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

	strategies, err := strategy.SelectActive(cfg.ActiveStrategies)
	if err != nil {
		log.Fatal(err)
	}

	positions, err := loadPositions(store, cfg)
	if err != nil {
		log.Fatal(err)
	}

	trader := newApp(cfg, store, positions, strategies)
	trader.run()
}

func newApp(cfg config.Config, store *storage.Store, positions *paper.Positions, strategies []strategy.Strategy) *app {
	symbols := cfg.Symbols
	state := make(map[string]*symbolRuntime, len(symbols))
	for _, symbol := range symbols {
		position, ok := positions.Get(symbol)
		if !ok {
			position = paper.Position{Quantity: 100}
			positions.Set(symbol, position)
		}
		state[symbol] = &symbolRuntime{
			price:     position.Price,
			lastPrice: position.Price,
		}
	}

	return &app{
		cfg:          cfg,
		store:        store,
		positions:    positions,
		strategies:   strategies,
		symbols:      symbols,
		state:        state,
		initialValue: positions.PortfolioValue(),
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

func (a *app) run() {
	a.renderStatus()

	ticker := time.NewTicker(a.cfg.CandleInterval)
	defer ticker.Stop()

	pollTicker := time.NewTicker(100 * time.Millisecond)
	defer pollTicker.Stop()

	for {
		select {
		case <-pollTicker.C:
			if err := a.processNewEvents(); err != nil {
				log.Fatal(err)
			}
		case <-ticker.C:
			if err := a.candle(); err != nil {
				log.Fatal(err)
			}
		}
	}
}

func (a *app) processNewEvents() error {
	cursor, err := a.store.GetAppStateInt64(cursorKey)
	if err != nil {
		return err
	}

	events, err := a.store.ListMarketTradeEventsAfter(cursor, 500)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return nil
	}

	a.positions.Lock()
	defer a.positions.Unlock()

	lastID := cursor
	for _, event := range events {
		lastID = event.ID
		runtime, ok := a.state[event.Symbol]
		if !ok {
			continue
		}

		runtime.price = event.Price
		runtime.volume += int(event.Volume)

		position, ok := a.positions.Get(event.Symbol)
		if !ok {
			continue
		}
		position.Price = event.Price
		a.positions.Set(event.Symbol, position)
	}

	return a.store.SetAppStateInt64(cursorKey, lastID)
}

func (a *app) candle() error {
	a.positions.Lock()
	defer a.positions.Unlock()

	a.renderStatus()

	for _, symbol := range a.symbols {
		runtime := a.state[symbol]
		position, _ := a.positions.Get(symbol)
		currentCandleVolume := runtime.volume - runtime.lastVolume
		delta := runtime.price - runtime.lastPrice

		avgVol, avgDelta, ok := averages(runtime.candles)
		if ok {
			a.runStrategies(symbol, position, currentCandleVolume, delta, avgVol, avgDelta)
		}

		runtime.candles = append(runtime.candles, candleSnapshot{Delta: delta, Volume: currentCandleVolume})
		if len(runtime.candles) > a.cfg.CandleRollingWindow {
			runtime.candles = runtime.candles[len(runtime.candles)-a.cfg.CandleRollingWindow:]
		}

		runtime.lastPrice = runtime.price
		runtime.lastCandleVolume = currentCandleVolume
		runtime.hasLastCandle = true
		runtime.lastVolume = runtime.volume
	}

	return a.store.SavePaperPositions(a.positions.Snapshot(), a.positions.Cash, cashKey, time.Now().Unix())
}

func averages(candles []candleSnapshot) (float32, float32, bool) {
	if len(candles) == 0 {
		return 0, 0, false
	}

	var totalVolume int
	var totalDelta float32
	for _, candle := range candles {
		totalVolume += candle.Volume
		totalDelta += candle.Delta
	}

	return float32(totalVolume) / float32(len(candles)), totalDelta / float32(len(candles)), true
}

func (a *app) runStrategies(symbol string, position paper.Position, currentCandleVolume int, delta float32, avgVol float32, avgDelta float32) {
	runtime := a.state[symbol]
	ctx := strategy.Context{
		Symbol:              symbol,
		Position:            strategy.Position{HasLastCandle: runtime.hasLastCandle, LastCandleVolume: runtime.lastCandleVolume},
		Delta:               delta,
		CurrentCandleVolume: currentCandleVolume,
		AverageDelta:        avgDelta,
		AverageVolume:       avgVol,
		PortfolioValue:      a.positions.PortfolioValue(),
	}

	if !position.HasPrice() {
		return
	}

	for _, activeStrategy := range a.strategies {
		signal := activeStrategy.Evaluate(ctx)
		if !signal.ShouldTrade() {
			continue
		}

		var (
			trade paper.Trade
			ok    bool
		)

		switch signal.Side {
		case strategy.SideBuy:
			trade, ok = a.positions.TryBuy(symbol, signal.Principal)
		case strategy.SideSell:
			trade, ok = a.positions.TrySell(symbol, signal.Principal)
		}
		if !ok {
			continue
		}

		trade.Strategy = activeStrategy.Name()
		now := time.Now().Unix()
		record := storage.PaperTrade{
			Symbol:              trade.Symbol,
			Side:                trade.Side,
			Strategy:            trade.Strategy,
			Timestamp:           now,
			Price:               trade.Price,
			Quantity:            trade.Quantity,
			Principal:           trade.Principal,
			Reason:              signal.Reason,
			CashAfter:           a.positions.Cash,
			PortfolioValueAfter: a.positions.PortfolioValue(),
		}
		if err := a.store.InsertPaperTrade(record); err != nil {
			log.Fatal(err)
		}

		updatedPosition, _ := a.positions.Get(symbol)
		position = updatedPosition
		ctx.PortfolioValue = a.positions.PortfolioValue()
	}
}

func (a *app) renderStatus() {
	current := a.positions.PortfolioValue()
	profit := current - a.initialValue
	line := fmt.Sprintf(
		"Paper trader | symbols=%d | strategies=%s | cash=$%.2f | portfolio=$%.2f | profit=%+.2f",
		len(a.symbols),
		strings.Join(strategy.Names(a.strategies), ","),
		a.positions.Cash,
		current,
		profit,
	)
	if len(line) < a.lastStatusLen {
		line += strings.Repeat(" ", a.lastStatusLen-len(line))
	}
	a.lastStatusLen = len(line)
	fmt.Printf("\r%s", line)
}
