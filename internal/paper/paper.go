package paper

import (
	"sort"
	"sync"
)

type Position struct {
	Price    float32
	Quantity float32
}

func (p Position) HasPrice() bool {
	return p.Price > 0
}

type Trade struct {
	Symbol    string
	Side      string
	Strategy  string
	Price     float32
	Quantity  float32
	Principal float32
}

type Positions struct {
	mu   sync.Mutex
	data map[string]Position
	Cash float32
}

func NewPositions(data map[string]Position, cash float32) *Positions {
	positions := make(map[string]Position, len(data))
	for symbol, position := range data {
		positions[symbol] = position
	}
	return &Positions{data: positions, Cash: cash}
}

func (p *Positions) Lock()   { p.mu.Lock() }
func (p *Positions) Unlock() { p.mu.Unlock() }

func (p *Positions) Get(symbol string) (Position, bool) {
	position, ok := p.data[symbol]
	return position, ok
}

func (p *Positions) Set(symbol string, position Position) {
	p.data[symbol] = position
}

func (p *Positions) Symbols() []string {
	symbols := make([]string, 0, len(p.data))
	for symbol := range p.data {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)
	return symbols
}

func (p *Positions) Snapshot() map[string]Position {
	snapshot := make(map[string]Position, len(p.data))
	for symbol, position := range p.data {
		snapshot[symbol] = position
	}
	return snapshot
}

func (p *Positions) TryBuy(symbol string, principal float32) (Trade, bool) {
	position := p.data[symbol]
	if p.Cash < principal || principal <= 0 || position.Price <= 0 {
		return Trade{}, false
	}

	quantity := principal / position.Price
	p.Cash -= principal
	position.Quantity += quantity
	p.data[symbol] = position

	return Trade{
		Symbol:    symbol,
		Side:      "BUY",
		Price:     position.Price,
		Quantity:  quantity,
		Principal: principal,
	}, true
}

func (p *Positions) TrySell(symbol string, principal float32) (Trade, bool) {
	position := p.data[symbol]
	if position.Quantity <= 0 || principal <= 0 || position.Price <= 0 {
		return Trade{}, false
	}

	quantity := principal / position.Price
	if quantity > position.Quantity {
		quantity = position.Quantity
		principal = quantity * position.Price
	}
	position.Quantity -= quantity
	p.Cash += principal
	p.data[symbol] = position

	return Trade{
		Symbol:    symbol,
		Side:      "SELL",
		Price:     position.Price,
		Quantity:  quantity,
		Principal: principal,
	}, true
}

func (p *Positions) PortfolioValue() float32 {
	total := p.Cash
	for _, position := range p.data {
		total += position.Quantity * position.Price
	}
	return total
}
