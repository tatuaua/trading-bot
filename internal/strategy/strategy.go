package strategy

import "fmt"

const (
	SideBuy  = "BUY"
	SideSell = "SELL"
)

type Name string

const (
	VolumeDelta   Name = "volume-delta"
	Momentum      Name = "momentum"
	MeanReversion Name = "mean-reversion"
)

type Strategy interface {
	Name() string
	Evaluate(Context) Signal
}

type Position struct {
	HasLastCandle    bool
	LastCandleVolume int
}

type Context struct {
	Symbol              string
	Position            Position
	Delta               float32
	CurrentCandleVolume int
	AverageDelta        float32
	AverageVolume       float32
	PortfolioValue      float32
}

type Signal struct {
	Side      string
	Principal float32
	Reason    string
}

func (s Signal) ShouldTrade() bool {
	return s.Side == SideBuy || s.Side == SideSell
}

type volumeDeltaStrategy struct{}

func (volumeDeltaStrategy) Name() string {
	return string(VolumeDelta)
}

func (volumeDeltaStrategy) Evaluate(ctx Context) Signal {
	if float32(ctx.CurrentCandleVolume) <= ctx.AverageVolume {
		return Signal{}
	}

	reason := fmt.Sprintf(
		"strategy=volume-delta delta=%+.4f avg_delta=%+.4f volume=%d avg_volume=%.2f",
		ctx.Delta,
		ctx.AverageDelta,
		ctx.CurrentCandleVolume,
		ctx.AverageVolume,
	)

	if ctx.Delta > ctx.AverageDelta {
		return Signal{Side: SideBuy, Principal: ctx.PortfolioValue * 0.01, Reason: reason}
	}
	if ctx.Delta < ctx.AverageDelta {
		return Signal{Side: SideSell, Principal: ctx.PortfolioValue * 0.01, Reason: reason}
	}

	return Signal{}
}

type momentumStrategy struct{}

func (momentumStrategy) Name() string {
	return string(Momentum)
}

func (momentumStrategy) Evaluate(ctx Context) Signal {
	if !ctx.Position.HasLastCandle {
		return Signal{}
	}

	volumeDelta := ctx.CurrentCandleVolume - ctx.Position.LastCandleVolume
	if volumeDelta <= 0 {
		return Signal{}
	}

	reason := fmt.Sprintf(
		"strategy=momentum delta=%+.4f volume_delta=%d volume=%d last_candle_volume=%d",
		ctx.Delta,
		volumeDelta,
		ctx.CurrentCandleVolume,
		ctx.Position.LastCandleVolume,
	)

	if ctx.Delta > 0 {
		return Signal{Side: SideBuy, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}
	if ctx.Delta < 0 {
		return Signal{Side: SideSell, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}

	return Signal{}
}

type meanReversionStrategy struct{}

func (meanReversionStrategy) Name() string {
	return string(MeanReversion)
}

func (meanReversionStrategy) Evaluate(ctx Context) Signal {
	if float32(ctx.CurrentCandleVolume) <= ctx.AverageVolume {
		return Signal{}
	}

	reason := fmt.Sprintf(
		"strategy=mean-reversion delta=%+.4f avg_delta=%+.4f volume=%d avg_volume=%.2f",
		ctx.Delta,
		ctx.AverageDelta,
		ctx.CurrentCandleVolume,
		ctx.AverageVolume,
	)

	if ctx.Delta < ctx.AverageDelta {
		return Signal{Side: SideBuy, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}
	if ctx.Delta > ctx.AverageDelta {
		return Signal{Side: SideSell, Principal: ctx.PortfolioValue * 0.005, Reason: reason}
	}

	return Signal{}
}

func Available() map[Name]Strategy {
	return map[Name]Strategy{
		VolumeDelta:   volumeDeltaStrategy{},
		Momentum:      momentumStrategy{},
		MeanReversion: meanReversionStrategy{},
	}
}

func SelectActive(activeNames []Name) ([]Strategy, error) {
	available := Available()
	selected := make([]Strategy, 0, len(activeNames))
	seen := make(map[Name]bool)

	for _, name := range activeNames {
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

func Names(strategies []Strategy) []string {
	names := make([]string, 0, len(strategies))
	for _, strategy := range strategies {
		names = append(names, strategy.Name())
	}
	return names
}
