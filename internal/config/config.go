package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"trade/internal/paper"
	"trade/internal/strategy"
)

const (
	defaultDBPath              = "demo.db"
	defaultCandleIntervalMS    = 500
	defaultCandleRollingWindow = 100
	defaultPaperStartingCash   = 100000
	defaultLLMIntervalMinutes  = 15
	defaultNewsLookbackHours   = 24
	defaultNewsPageSize        = 20
)

var defaultSymbols = []string{
	"AAPL",
	"MSFT",
	"GOOG",
	"AMZN",
	"NVDA",
	"META",
	"TSLA",
	"AVGO",
	"BRK.B",
	"JPM",
	"SPCX",
}

type Config struct {
	FinnhubToken        string
	NewsAPIKey          string
	AWSRegion           string
	BedrockModelID      string
	DBPath              string
	Symbols             []string
	CandleInterval      time.Duration
	CandleRollingWindow int
	ActiveStrategies    []strategy.Name
	PaperStartingCash   float32
	LLMTraderEnabled    bool
	LLMInterval         time.Duration
	NewsQueryMap        map[string]string
	NewsLookback        time.Duration
	NewsPageSize        int
}

func Load() (Config, error) {
	_ = godotenv.Load()

	candleIntervalMS, err := intFromEnv("CANDLE_INTERVAL_MS", defaultCandleIntervalMS)
	if err != nil {
		return Config{}, err
	}

	candleRollingWindow, err := intFromEnv("CANDLE_ROLLING_WINDOW", defaultCandleRollingWindow)
	if err != nil {
		return Config{}, err
	}

	paperStartingCash, err := float32FromEnv("PAPER_STARTING_CASH", defaultPaperStartingCash)
	if err != nil {
		return Config{}, err
	}

	llmIntervalMinutes, err := intFromEnv("LLM_INTERVAL_MINUTES", defaultLLMIntervalMinutes)
	if err != nil {
		return Config{}, err
	}

	newsLookbackHours, err := intFromEnv("NEWS_LOOKBACK_HOURS", defaultNewsLookbackHours)
	if err != nil {
		return Config{}, err
	}

	newsPageSize, err := intFromEnv("NEWS_PAGE_SIZE", defaultNewsPageSize)
	if err != nil {
		return Config{}, err
	}
	if newsPageSize > 100 {
		return Config{}, fmt.Errorf("NEWS_PAGE_SIZE must be 100 or less")
	}

	llmTraderEnabled, err := boolFromEnv("LLM_TRADER_ENABLED", false)
	if err != nil {
		return Config{}, err
	}

	symbols := symbolsFromEnv()
	return Config{
		FinnhubToken:        os.Getenv("FINNHUB_TOKEN"),
		NewsAPIKey:          os.Getenv("NEWSAPI_KEY"),
		AWSRegion:           os.Getenv("AWS_REGION"),
		BedrockModelID:      os.Getenv("BEDROCK_MODEL_ID"),
		DBPath:              stringFromEnv("DB_PATH", defaultDBPath),
		Symbols:             symbols,
		CandleInterval:      time.Duration(candleIntervalMS) * time.Millisecond,
		CandleRollingWindow: candleRollingWindow,
		ActiveStrategies:    strategiesFromEnv(),
		PaperStartingCash:   paperStartingCash,
		LLMTraderEnabled:    llmTraderEnabled,
		LLMInterval:         time.Duration(llmIntervalMinutes) * time.Minute,
		NewsQueryMap:        newsQueryMapFromEnv(symbols),
		NewsLookback:        time.Duration(newsLookbackHours) * time.Hour,
		NewsPageSize:        newsPageSize,
	}, nil
}

func DefaultPortfolio(symbols []string) map[string]paper.Position {
	positions := make(map[string]paper.Position, len(symbols))
	for _, symbol := range symbols {
		positions[symbol] = paper.Position{Quantity: 100}
	}
	return positions
}

func stringFromEnv(key string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func intFromEnv(key string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be positive", key)
	}
	return parsed, nil
}

func float32FromEnv(key string, fallback float32) (float32, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseFloat(value, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be a number: %w", key, err)
	}
	if parsed < 0 {
		return 0, fmt.Errorf("%s must not be negative", key)
	}
	return float32(parsed), nil
}

func boolFromEnv(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", key, err)
	}
	return parsed, nil
}

func symbolsFromEnv() []string {
	value := strings.TrimSpace(os.Getenv("SYMBOLS"))
	if value == "" {
		return append([]string(nil), defaultSymbols...)
	}
	return splitCSV(value)
}

func newsQueryMapFromEnv(symbols []string) map[string]string {
	queries := make(map[string]string, len(symbols))
	for _, symbol := range symbols {
		queries[symbol] = symbol
	}

	value := strings.TrimSpace(os.Getenv("NEWS_QUERY_MAP"))
	if value == "" {
		return queries
	}

	for _, entry := range strings.Split(value, ",") {
		symbol, query, ok := strings.Cut(entry, ":")
		symbol = strings.TrimSpace(symbol)
		query = strings.TrimSpace(query)
		if ok && symbol != "" && query != "" {
			queries[symbol] = query
		}
	}
	return queries
}

func strategiesFromEnv() []strategy.Name {
	value := strings.TrimSpace(os.Getenv("ACTIVE_STRATEGIES"))
	if value == "" {
		return []strategy.Name{strategy.VolumeDelta}
	}

	parts := splitCSV(value)
	names := make([]strategy.Name, 0, len(parts))
	for _, part := range parts {
		names = append(names, strategy.Name(part))
	}
	return names
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	values := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" && !seen[trimmed] {
			values = append(values, trimmed)
			seen[trimmed] = true
		}
	}
	return values
}
