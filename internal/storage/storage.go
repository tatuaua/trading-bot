package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"trade/internal/paper"
)

type Store struct {
	db *sql.DB
}

type MarketTradeEvent struct {
	ID         int64
	ReceivedAt int64
	SourceAt   int64
	Symbol     string
	Price      float32
	Volume     float64
}

type PaperTrade struct {
	Symbol              string
	Side                string
	Strategy            string
	Timestamp           int64
	Price               float32
	Quantity            float32
	Principal           float32
	Reason              string
	CashAfter           float32
	PortfolioValueAfter float32
}

type LLMDecision struct {
	ID             int64
	Timestamp      int64
	ModelID        string
	ContextSummary string
	RawResponse    string
	ParseStatus    string
	ErrorText      string
}

type LLMRecommendation struct {
	DecisionID int64
	Symbol     string
	Action     string
	Principal  float32
	Confidence float32
	Reason     string
	Executed   bool
	TradeID    int64
}

func New(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) EnsureSchema() error {
	statements := []string{
		`DROP TABLE IF EXISTS candles;`,
		`DROP TABLE IF EXISTS trades;`,
		`CREATE TABLE IF NOT EXISTS market_trade_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			received_at BIGINT NOT NULL,
			source_at BIGINT NOT NULL DEFAULT 0,
			symbol TEXT NOT NULL,
			price REAL NOT NULL,
			volume REAL NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_market_trade_events_id ON market_trade_events (id);`,
		`CREATE INDEX IF NOT EXISTS idx_market_trade_events_symbol_id ON market_trade_events (symbol, id);`,
		`CREATE TABLE IF NOT EXISTS paper_trades (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			symbol TEXT NOT NULL,
			side TEXT NOT NULL,
			strategy TEXT NOT NULL,
			timestamp BIGINT NOT NULL,
			price REAL NOT NULL,
			quantity REAL NOT NULL,
			principal REAL NOT NULL,
			reason TEXT NOT NULL,
			cash_after REAL NOT NULL,
			portfolio_value_after REAL NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS paper_positions (
			symbol TEXT PRIMARY KEY,
			quantity REAL NOT NULL,
			price REAL NOT NULL,
			updated_at BIGINT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS app_state (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS llm_decisions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp BIGINT NOT NULL,
			model_id TEXT NOT NULL,
			context_summary TEXT NOT NULL,
			raw_response TEXT NOT NULL,
			parse_status TEXT NOT NULL,
			error_text TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS llm_recommendations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			decision_id BIGINT NOT NULL,
			symbol TEXT NOT NULL,
			action TEXT NOT NULL,
			principal REAL NOT NULL,
			confidence REAL NOT NULL,
			reason TEXT NOT NULL,
			executed INTEGER NOT NULL,
			trade_id BIGINT NOT NULL DEFAULT 0
		);`,
	}

	for _, statement := range statements {
		if _, err := s.db.Exec(statement); err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) InsertMarketTradeEvents(events []MarketTradeEvent) error {
	if len(events) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO market_trade_events (received_at, source_at, symbol, price, volume) VALUES (?, ?, ?, ?, ?);`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, event := range events {
		if _, err := stmt.Exec(event.ReceivedAt, event.SourceAt, event.Symbol, event.Price, event.Volume); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ListMarketTradeEventsAfter(afterID int64, limit int) ([]MarketTradeEvent, error) {
	rows, err := s.db.Query(
		`SELECT id, received_at, source_at, symbol, price, volume
		FROM market_trade_events
		WHERE id > ?
		ORDER BY id ASC
		LIMIT ?;`,
		afterID,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []MarketTradeEvent
	for rows.Next() {
		var event MarketTradeEvent
		if err := rows.Scan(&event.ID, &event.ReceivedAt, &event.SourceAt, &event.Symbol, &event.Price, &event.Volume); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return events, nil
}

func (s *Store) InsertPaperTrade(trade PaperTrade) error {
	_, err := s.InsertPaperTradeWithID(trade)
	return err
}

func (s *Store) InsertPaperTradeWithID(trade PaperTrade) (int64, error) {
	result, err := s.db.Exec(
		`INSERT INTO paper_trades (
			symbol,
			side,
			strategy,
			timestamp,
			price,
			quantity,
			principal,
			reason,
			cash_after,
			portfolio_value_after
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
		trade.Symbol,
		trade.Side,
		trade.Strategy,
		trade.Timestamp,
		trade.Price,
		trade.Quantity,
		trade.Principal,
		trade.Reason,
		trade.CashAfter,
		trade.PortfolioValueAfter,
	)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *Store) ListRecentPaperTrades(limit int) ([]PaperTrade, error) {
	if limit <= 0 {
		return nil, nil
	}

	rows, err := s.db.Query(
		`SELECT
			symbol,
			side,
			strategy,
			timestamp,
			price,
			quantity,
			principal,
			reason,
			cash_after,
			portfolio_value_after
		FROM paper_trades
		ORDER BY timestamp DESC, id DESC
		LIMIT ?;`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var trades []PaperTrade
	for rows.Next() {
		var trade PaperTrade
		if err := rows.Scan(
			&trade.Symbol,
			&trade.Side,
			&trade.Strategy,
			&trade.Timestamp,
			&trade.Price,
			&trade.Quantity,
			&trade.Principal,
			&trade.Reason,
			&trade.CashAfter,
			&trade.PortfolioValueAfter,
		); err != nil {
			return nil, err
		}
		trades = append(trades, trade)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return trades, nil
}

func (s *Store) InsertLLMDecision(decision LLMDecision) (int64, error) {
	result, err := s.db.Exec(
		`INSERT INTO llm_decisions (
			timestamp,
			model_id,
			context_summary,
			raw_response,
			parse_status,
			error_text
		) VALUES (?, ?, ?, ?, ?, ?);`,
		decision.Timestamp,
		decision.ModelID,
		decision.ContextSummary,
		decision.RawResponse,
		decision.ParseStatus,
		decision.ErrorText,
	)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *Store) InsertLLMRecommendation(recommendation LLMRecommendation) error {
	executed := 0
	if recommendation.Executed {
		executed = 1
	}

	_, err := s.db.Exec(
		`INSERT INTO llm_recommendations (
			decision_id,
			symbol,
			action,
			principal,
			confidence,
			reason,
			executed,
			trade_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?);`,
		recommendation.DecisionID,
		recommendation.Symbol,
		recommendation.Action,
		recommendation.Principal,
		recommendation.Confidence,
		recommendation.Reason,
		executed,
		recommendation.TradeID,
	)
	return err
}

func (s *Store) SavePaperPositions(snapshot map[string]paper.Position, cash float32, cashKey string, updatedAt int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(
		`INSERT INTO paper_positions (symbol, quantity, price, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(symbol) DO UPDATE SET
			quantity = excluded.quantity,
			price = excluded.price,
			updated_at = excluded.updated_at;`,
	)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for symbol, position := range snapshot {
		if _, err := stmt.Exec(symbol, position.Quantity, position.Price, updatedAt); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(
		`INSERT INTO app_state (key, value)
		VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value;`,
		cashKey,
		fmt.Sprintf("%f", cash),
	); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) LoadPaperPositions(cashKey string) (map[string]paper.Position, float32, bool, error) {
	rows, err := s.db.Query(`SELECT symbol, quantity, price FROM paper_positions ORDER BY symbol ASC;`)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()

	positions := make(map[string]paper.Position)
	for rows.Next() {
		var symbol string
		var position paper.Position
		if err := rows.Scan(&symbol, &position.Quantity, &position.Price); err != nil {
			return nil, 0, false, err
		}
		positions[symbol] = position
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, err
	}

	if len(positions) == 0 {
		return nil, 0, false, nil
	}

	cashText, ok, err := s.getAppState(cashKey)
	if err != nil {
		return nil, 0, false, err
	}
	if !ok {
		return nil, 0, false, fmt.Errorf("paper positions exist but %s is missing", cashKey)
	}

	cash, err := strconv.ParseFloat(cashText, 32)
	if err != nil {
		return nil, 0, false, err
	}

	return positions, float32(cash), true, nil
}

func (s *Store) GetAppStateInt64(key string) (int64, error) {
	value, ok, err := s.getAppState(key)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}

	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, err
	}
	return parsed, nil
}

func (s *Store) SetAppStateInt64(key string, value int64) error {
	_, err := s.db.Exec(
		`INSERT INTO app_state (key, value)
		VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value;`,
		key,
		strconv.FormatInt(value, 10),
	)
	return err
}

func (s *Store) getAppState(key string) (string, bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM app_state WHERE key = ?;`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}
