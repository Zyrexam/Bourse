package bots

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/fiston-user/bourse/internal/market"
)


type Maker struct {
	Quoter
	Client *Client
	Fair   *Walk
	Every  time.Duration 
	Log    *slog.Logger

	start   int64            
	resting map[Quote]uint64 
	ids     int              
}


func (m *Maker) Run(ctx context.Context) error {
	start, err := m.Client.Holding(ctx, m.In.Symbol)
	if err != nil {
		return err
	}
	m.start, m.resting = start, map[Quote]uint64{}
	defer m.cancelAll()
	tick := time.NewTicker(m.Every)
	defer tick.Stop()
	for {
		if err := m.requote(ctx); err != nil && ctx.Err() == nil {
			m.Log.Warn("quoting failed", "symbol", m.In.Symbol, "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}


func (m *Maker) order(q Quote) Order {
	m.ids++
	return Order{ClientOrderID: fmt.Sprintf("mm-%s-%d", started, m.ids), Symbol: m.In.Symbol,
		Side: sideName(q.Side), TimeInForce: "gtc", Price: m.In.FormatPrice(q.Price), Qty: int64(q.Qty),
		PostOnly: true}
}



func (m *Maker) cancelAll() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n := 0
	for _, id := range m.resting {
		if err := m.Client.Cancel(ctx, m.In.Symbol, id); err == nil {
			n++
		}
	}
	m.Log.Info("quotes cancelled", "symbol", m.In.Symbol, "orders", n)
}


var started = strconv.FormatInt(time.Now().Unix(), 36)

func sideName(s market.Side) string {
	if s == market.Buy {
		return "buy"
	}
	return "sell"
}


func (m *Maker) requote(ctx context.Context) error {
	held, err := m.Client.Holding(ctx, m.In.Symbol)
	if err != nil {
		return err
	}
	want := m.Quotes(m.Fair.Step(), market.Qty(held-m.start))
	stale, missing := diff(m.resting, want)
	
	for _, q := range stale {
		err := m.Client.Cancel(ctx, m.In.Symbol, m.resting[q])
		if err != nil && !errors.Is(err, ErrGone) {
			return err
		}
		delete(m.resting, q)
	}
	for _, q := range missing {
		p, err := m.Client.Place(ctx, m.order(q))
		if err != nil {
			return err
		}
		if p.Rests() {
			m.resting[q] = p.OrderID
		}
	}
	return nil
}
