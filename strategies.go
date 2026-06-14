package main

import "fmt"

const (
	SideBuy  = "BUY"
	SideSell = "SELL"
)

type StrategyName string

const (
	StrategyVolumeDelta   StrategyName = "volume-delta"
	StrategyMomentum      StrategyName = "momentum"
	StrategyMeanReversion StrategyName = "mean-reversion"
)

var activeStrategyNames = []StrategyName{
	StrategyVolumeDelta,
}

type Strategy interface {
	Name() string
	Evaluate(StrategyContext) StrategySignal
}

type StrategyContext struct {
	Symbol              string
	Position            Position
	Delta               float32
	CurrentCandleVolume int
	AverageDelta        float32
	AverageVolume       float32
	PortfolioValue      float32
}

type StrategySignal struct {
	Side      string
	Principal float32
	Reason    string
}

func (s StrategySignal) ShouldTrade() bool {
	return s.Side == SideBuy || s.Side == SideSell
}

type volumeDeltaStrategy struct{}

func (volumeDeltaStrategy) Name() string {
	return string(StrategyVolumeDelta)
}

func (volumeDeltaStrategy) Evaluate(ctx StrategyContext) StrategySignal {
	if float32(ctx.CurrentCandleVolume) <= ctx.AverageVolume {
		return StrategySignal{}
	}

	reason := fmt.Sprintf(
		"strategy=volume-delta delta=%+.4f avg_delta=%+.4f volume=%d avg_volume=%.2f",
		ctx.Delta,
		ctx.AverageDelta,
		ctx.CurrentCandleVolume,
		ctx.AverageVolume,
	)

	if ctx.Delta > ctx.AverageDelta {
		return StrategySignal{Side: SideBuy, Principal: ctx.PortfolioValue * 0.01, Reason: reason}
	}
	if ctx.Delta < ctx.AverageDelta {
		return StrategySignal{Side: SideSell, Principal: ctx.PortfolioValue * 0.01, Reason: reason}
	}

	return StrategySignal{}
}

type momentumStrategy struct{}

func (momentumStrategy) Name() string {
	return string(StrategyMomentum)
}

func (momentumStrategy) Evaluate(ctx StrategyContext) StrategySignal {
	if !ctx.Position.hasLastCandle {
		return StrategySignal{}
	}

	volumeDelta := ctx.CurrentCandleVolume - ctx.Position.lastCandleVolume
	if volumeDelta <= 0 {
		return StrategySignal{}
	}

	reason := fmt.Sprintf(
		"strategy=momentum delta=%+.4f volume_delta=%d volume=%d last_candle_volume=%d",
		ctx.Delta,
		volumeDelta,
		ctx.CurrentCandleVolume,
		ctx.Position.lastCandleVolume,
	)

	if ctx.Delta > 0 {
		return StrategySignal{Side: SideBuy, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}
	if ctx.Delta < 0 {
		return StrategySignal{Side: SideSell, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}

	return StrategySignal{}
}

type meanReversionStrategy struct{}

func (meanReversionStrategy) Name() string {
	return string(StrategyMeanReversion)
}

func (meanReversionStrategy) Evaluate(ctx StrategyContext) StrategySignal {
	if float32(ctx.CurrentCandleVolume) <= ctx.AverageVolume {
		return StrategySignal{}
	}

	reason := fmt.Sprintf(
		"strategy=mean-reversion delta=%+.4f avg_delta=%+.4f volume=%d avg_volume=%.2f",
		ctx.Delta,
		ctx.AverageDelta,
		ctx.CurrentCandleVolume,
		ctx.AverageVolume,
	)

	if ctx.Delta < ctx.AverageDelta {
		return StrategySignal{Side: SideBuy, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}
	if ctx.Delta > ctx.AverageDelta {
		return StrategySignal{Side: SideSell, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}

	return StrategySignal{}
}

func availableStrategies() map[StrategyName]Strategy {
	return map[StrategyName]Strategy{
		StrategyVolumeDelta:   volumeDeltaStrategy{},
		StrategyMomentum:      momentumStrategy{},
		StrategyMeanReversion: meanReversionStrategy{},
	}
}

func selectActiveStrategies() ([]Strategy, error) {
	available := availableStrategies()
	selected := make([]Strategy, 0, len(activeStrategyNames))
	seen := make(map[StrategyName]bool)

	for _, name := range activeStrategyNames {
		if seen[name] {
			continue
		}

		strategy, ok := available[name]
		if !ok {
			return nil, fmt.Errorf("unknown strategy %q", name)
		}

		selected = append(selected, strategy)
		seen[name] = true
	}

	if len(selected) == 0 {
		return nil, fmt.Errorf("no strategies selected")
	}

	return selected, nil
}

func strategyNames(strategies []Strategy) []string {
	names := make([]string, 0, len(strategies))
	for _, strategy := range strategies {
		names = append(names, strategy.Name())
	}
	return names
}
