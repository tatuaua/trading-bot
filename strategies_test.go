package main

import "testing"

func TestSelectActiveStrategiesDefaultsToVolumeDelta(t *testing.T) {
	original := activeStrategyNames
	activeStrategyNames = []StrategyName{StrategyVolumeDelta}
	defer func() { activeStrategyNames = original }()

	strategies, err := selectActiveStrategies()
	if err != nil {
		t.Fatalf("selectActiveStrategies returned error: %v", err)
	}

	if len(strategies) != 1 {
		t.Fatalf("expected 1 strategy, got %d", len(strategies))
	}
	if strategies[0].Name() != "volume-delta" {
		t.Fatalf("expected volume-delta, got %q", strategies[0].Name())
	}
}

func TestSelectActiveStrategiesSupportsMultipleStrategies(t *testing.T) {
	original := activeStrategyNames
	activeStrategyNames = []StrategyName{
		StrategyVolumeDelta,
		StrategyMomentum,
		StrategyMeanReversion,
	}
	defer func() { activeStrategyNames = original }()

	strategies, err := selectActiveStrategies()
	if err != nil {
		t.Fatalf("selectActiveStrategies returned error: %v", err)
	}

	names := strategyNames(strategies)
	expected := []string{"volume-delta", "momentum", "mean-reversion"}
	for i := range expected {
		if names[i] != expected[i] {
			t.Fatalf("expected strategy %d to be %q, got %q", i, expected[i], names[i])
		}
	}
}

func TestSelectActiveStrategiesRejectsUnknownStrategy(t *testing.T) {
	original := activeStrategyNames
	activeStrategyNames = []StrategyName{StrategyVolumeDelta, "unknown"}
	defer func() { activeStrategyNames = original }()

	if _, err := selectActiveStrategies(); err == nil {
		t.Fatal("expected unknown strategy error")
	}
}

func TestVolumeDeltaStrategyPreservesExistingBuySignal(t *testing.T) {
	signal := volumeDeltaStrategy{}.Evaluate(StrategyContext{
		Delta:               1.2,
		CurrentCandleVolume: 200,
		AverageDelta:        0.5,
		AverageVolume:       100,
		PortfolioValue:      10000,
	})

	if signal.Side != SideBuy {
		t.Fatalf("expected buy signal, got %q", signal.Side)
	}
	if signal.Principal != 100 {
		t.Fatalf("expected principal 100, got %f", signal.Principal)
	}
}

func TestMeanReversionStrategyTradesOppositeVolumeDelta(t *testing.T) {
	signal := meanReversionStrategy{}.Evaluate(StrategyContext{
		Delta:               1.2,
		CurrentCandleVolume: 200,
		AverageDelta:        0.5,
		AverageVolume:       100,
		PortfolioValue:      10000,
	})

	if signal.Side != SideSell {
		t.Fatalf("expected sell signal, got %q", signal.Side)
	}
	if signal.Principal != 50 {
		t.Fatalf("expected principal 50, got %f", signal.Principal)
	}
}
