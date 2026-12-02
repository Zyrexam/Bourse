package bots

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/fiston-user/bourse/internal/market"
)



type Taker struct {
	In         market.Instrument
	Client     *Client
	MarketData string  
	Rate       float64 
	Lots       int     
	Through    int     
	Rand       *rand.Rand
	Log        *slog.Logger

	ids int 
}


func (t *Taker) Run(ctx context.Context) error {
	var wait time.Duration
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		
		wait = time.Duration(t.Rand.ExpFloat64() / t.Rate * float64(time.Second))
		side := market.Side(1 + t.Rand.IntN(2))
		qty := t.In.LotSize * market.Qty(1+t.Rand.IntN(t.Lots))
		if _, err := t.Take(ctx, side, qty); err != nil && ctx.Err() == nil {
			t.Log.Warn("taking failed", "symbol", t.In.Symbol, "err", err)
			wait = time.Second 
		}
	}
}


func (t *Taker) Take(ctx context.Context, side market.Side, qty market.Qty) (Placed, error) {
	
	best, err := Best(ctx, t.MarketData, t.In.Symbol, side.Opposite())
	if err != nil || best == 0 {
		return Placed{}, err 
	}
	through := market.Price(t.Through) * t.In.TickSize
	price := best + through
	if side == market.Sell {
		price = max(t.In.TickSize, best-through)
	}
	t.ids++
	return t.Client.Place(ctx, Order{ClientOrderID: fmt.Sprintf("tk-%s-%d", started, t.ids),
		Symbol: t.In.Symbol, Side: sideName(side), TimeInForce: "ioc", Price: t.In.FormatPrice(price),
		Qty: int64(qty)})
}
