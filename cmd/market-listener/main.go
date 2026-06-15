package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"time"

	"github.com/gorilla/websocket"
	_ "github.com/ncruces/go-sqlite3/driver"

	"trade/internal/config"
	"trade/internal/market"
	"trade/internal/storage"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.FinnhubToken == "" {
		log.Fatal("FINNHUB_TOKEN is not set")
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

	conn, _, err := websocket.DefaultDialer.Dial("wss://ws.finnhub.io?token="+cfg.FinnhubToken, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	for _, symbol := range cfg.Symbols {
		msg, _ := json.Marshal(map[string]any{"type": "subscribe", "symbol": symbol})
		if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			log.Fatal(err)
		}
		log.Printf("subscribed to %s", symbol)
	}

	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			log.Fatal(err)
		}

		events, err := market.ParseTradeEvents(payload, time.Now())
		if err != nil {
			log.Printf("ignoring websocket message: %v", err)
			continue
		}
		if len(events) == 0 {
			continue
		}

		if err := store.InsertMarketTradeEvents(events); err != nil {
			log.Fatal(err)
		}
	}
}
