

package bots

import (
	"math/rand/v2"

	"github.com/fiston-user/bourse/internal/market"
)


type Walk struct {
	Price market.Price
	Tick  market.Price
	Rand  *rand.Rand
}


func (w *Walk) Step() market.Price {
	w.Price = max(w.Tick, w.Price+market.Price(w.Rand.IntN(3)-1)*w.Tick)
	return w.Price
}


type Quoter struct {
	In     market.Instrument
	Levels int        
	Spread int        
	Size   market.Qty 
	Limit  market.Qty 
	Skew   int        
}


type Quote struct {
	Side  market.Side
	Price market.Price
	Qty   market.Qty
}


func (q Quoter) Quotes(fair market.Price, pos market.Qty) []Quote {
	tick := q.In.TickSize
	
	mid := fair - market.Price(int64(q.Skew)*int64(pos)/int64(q.Limit))*tick
	var out []Quote
	for i := range q.Levels {
		gap := market.Price(q.Spread+i) * tick
		if pos < q.Limit && mid > gap {
			out = append(out, Quote{market.Buy, mid - gap, q.Size})
		}
		if pos > -q.Limit {
			out = append(out, Quote{market.Sell, mid + gap, q.Size})
		}
	}
	return out
}



func diff(resting map[Quote]uint64, want []Quote) (stale, missing []Quote) {
	keep := map[Quote]bool{}
	for _, q := range want {
		keep[q] = true
		if _, ok := resting[q]; !ok {
			missing = append(missing, q)
		}
	}
	for q := range resting {
		if !keep[q] {
			stale = append(stale, q)
		}
	}
	return stale, missing
}
