package market

import (
	"testing"
	"time"
)

func TestParseTradeEvents(t *testing.T) {
	receivedAt := time.Unix(100, 2000000)
	events, err := ParseTradeEvents([]byte(`{"type":"trade","data":[{"p":12.5,"s":"AAPL","t":12345,"v":3},{"p":20,"s":"MSFT","t":12346,"v":4.5}]}`), receivedAt)
	if err != nil {
		t.Fatalf("ParseTradeEvents returned error: %v", err)
	}

	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].Symbol != "AAPL" || events[0].Price != 12.5 || events[0].Volume != 3 {
		t.Fatalf("unexpected first event: %+v", events[0])
	}
	if events[0].ReceivedAt != receivedAt.UnixMilli() || events[0].SourceAt != 12345 {
		t.Fatalf("unexpected timestamps: %+v", events[0])
	}
}

func TestParseTradeEventsIgnoresNonTradeMessages(t *testing.T) {
	events, err := ParseTradeEvents([]byte(`{"type":"ping"}`), time.Now())
	if err != nil {
		t.Fatalf("ParseTradeEvents returned error: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("expected no events, got %d", len(events))
	}
}
