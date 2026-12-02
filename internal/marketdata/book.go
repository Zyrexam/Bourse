

package marketdata

import (
	"cmp"
	"slices"

	boursev1 "github.com/fiston-user/bourse/gen/bourse/v1"
	"github.com/fiston-user/bourse/internal/market"
)


type Level struct {
	Price market.Price `json:"price"`
	Qty   market.Qty   `json:"qty"`
}


type depth struct {
	bids, asks map[market.Price]market.Qty
}

func newDepth() depth {
	return depth{bids: map[market.Price]market.Qty{}, asks: map[market.Price]market.Qty{}}
}


func (d *depth) side(s market.Side) map[market.Price]market.Qty {
	if s == market.Buy {
		return d.bids
	}
	return d.asks
}



func (d *depth) levels(s market.Side, n int) []Level {
	out := make([]Level, 0, len(d.side(s)))
	for p, q := range d.side(s) {
		out = append(out, Level{p, q})
	}
	slices.SortFunc(out, func(a, b Level) int {
		if s == market.Buy {
			return cmp.Compare(b.Price, a.Price)
		}
		return cmp.Compare(a.Price, b.Price)
	})
	return out[:min(n, len(out))]
}


func (d *depth) apply(x *boursev1.Execution) (market.Side, Level, bool) {
	side, qty := market.Side(x.GetSide()), market.Qty(x.GetQty())
	switch x.GetKind() {
	case boursev1.EventKind_EVENT_KIND_RESTED:
		
	case boursev1.EventKind_EVENT_KIND_TRADED:
		side, qty = side.Opposite(), -qty 
	case boursev1.EventKind_EVENT_KIND_CANCELLED:
		if x.GetPrice() == 0 {
			return 0, Level{}, false 
		}
		qty = -qty
	default:
		return 0, Level{}, false 
	}
	levels := d.side(side)
	p := market.Price(x.GetPrice())
	levels[p] += qty
	if levels[p] == 0 {
		delete(levels, p)
	}
	return side, Level{p, levels[p]}, true
}
