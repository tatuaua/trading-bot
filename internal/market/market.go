package market

import (
	"encoding/json"
	"fmt"
	"time"

	"trade/internal/storage"
)

type wsMessage struct {
	Type string    `json:"type"`
	Data []wsTrade `json:"data"`
}

type wsTrade struct {
	Price     float32 `json:"p"`
	Symbol    string  `json:"s"`
	Timestamp int64   `json:"t"`
	Volume    float64 `json:"v"`
}

func ParseTradeEvents(payload []byte, receivedAt time.Time) ([]storage.MarketTradeEvent, error) {
	var msg wsMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return nil, err
	}
	if msg.Type != "trade" {
		return nil, nil
	}

	events := make([]storage.MarketTradeEvent, 0, len(msg.Data))
	for _, trade := range msg.Data {
		if trade.Symbol == "" {
			return nil, fmt.Errorf("trade event missing symbol")
		}
		if trade.Price <= 0 {
			return nil, fmt.Errorf("trade event for %s has non-positive price", trade.Symbol)
		}
		if trade.Volume < 0 {
			return nil, fmt.Errorf("trade event for %s has negative volume", trade.Symbol)
		}

		events = append(events, storage.MarketTradeEvent{
			ReceivedAt: receivedAt.UnixMilli(),
			SourceAt:   trade.Timestamp,
			Symbol:     trade.Symbol,
			Price:      trade.Price,
			Volume:     trade.Volume,
		})
	}

	return events, nil
}
