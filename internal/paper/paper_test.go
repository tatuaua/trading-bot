package paper

import "testing"

func TestTryBuyAndSell(t *testing.T) {
	positions := NewPositions(map[string]Position{"AAPL": {Price: 10, Quantity: 1}}, 100)

	buy, ok := positions.TryBuy("AAPL", 50)
	if !ok {
		t.Fatal("expected buy to succeed")
	}
	if buy.Quantity != 5 || positions.Cash != 50 {
		t.Fatalf("unexpected buy result: trade=%+v cash=%f", buy, positions.Cash)
	}

	sell, ok := positions.TrySell("AAPL", 30)
	if !ok {
		t.Fatal("expected sell to succeed")
	}
	if sell.Quantity != 3 || positions.Cash != 80 {
		t.Fatalf("unexpected sell result: trade=%+v cash=%f", sell, positions.Cash)
	}
}

func TestTrySellCapsAtHeldQuantity(t *testing.T) {
	positions := NewPositions(map[string]Position{"AAPL": {Price: 10, Quantity: 2}}, 0)

	trade, ok := positions.TrySell("AAPL", 100)
	if !ok {
		t.Fatal("expected sell to succeed")
	}
	if trade.Quantity != 2 || trade.Principal != 20 || positions.Cash != 20 {
		t.Fatalf("unexpected capped sell result: trade=%+v cash=%f", trade, positions.Cash)
	}
}
