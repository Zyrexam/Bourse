
package book

import (
	"cmp"
	"errors"
	"slices"

	"github.com/fiston-user/bourse/internal/market"
)


var ErrDuplicateID = errors.New("an order with this ID is already in the book")


const room = 1 << 16


type side struct {
	levels  []*level 
	byPrice map[market.Price]*level
	dir     int 
	
	spare []*level
}


func (s *side) find(p market.Price) int {
	i, _ := slices.BinarySearchFunc(s.levels, p, func(l *level, p market.Price) int {
		return s.dir * cmp.Compare(l.price, p)
	})
	return i
}


func (s *side) levelAt(p market.Price) *level {
	if l, ok := s.byPrice[p]; ok {
		return l
	}
	var l *level
	if n := len(s.spare); n > 0 {
		l, s.spare = s.spare[n-1], s.spare[:n-1]
		l.price = p
	} else {
		l = &level{price: p}
	}
	s.levels = slices.Insert(s.levels, s.find(p), l)
	s.byPrice[p] = l
	return l
}


func (s *side) drop(l *level) {
	i := s.find(l.price)
	s.levels = slices.Delete(s.levels, i, i+1)
	delete(s.byPrice, l.price)
	s.spare = append(s.spare, l)
}


func (s *side) best() *level {
	if len(s.levels) == 0 {
		return nil
	}
	return s.levels[len(s.levels)-1]
}


// Not safe for concurrent use; one goroutine owns it.
type Book struct {
	Instrument market.Instrument
	bids, asks side
	orders     map[uint64]*node
	
	free *node

	trades []Trade // reused by every Submit
}


func New(in market.Instrument) *Book {
	return &Book{
		Instrument: in,
		bids:       side{byPrice: map[market.Price]*level{}, dir: 1},
		asks:       side{byPrice: map[market.Price]*level{}, dir: -1},
		orders:     make(map[uint64]*node, room),
	}
}

func (b *Book) sideOf(s market.Side) *side {
	if s == market.Buy {
		return &b.bids
	}
	return &b.asks
}


func (b *Book) Add(o market.Order) error {
	if _, ok := b.orders[o.ID]; ok {
		return ErrDuplicateID
	}
	b.rest(o)
	return nil
}


func (b *Book) rest(o market.Order) {
	n := b.alloc(o)
	b.sideOf(o.Side).levelAt(o.Price).push(n)
	b.orders[o.ID] = n
}


func (b *Book) Cancel(id uint64) bool {
	n, ok := b.orders[id]
	if !ok {
		return false
	}
	b.remove(n)
	return true
}


func (b *Book) Order(id uint64) (market.Order, bool) {
	n, ok := b.orders[id]
	if !ok {
		return market.Order{}, false
	}
	return n.order, true
}


func (b *Book) remove(n *node) {
	l := n.level
	l.remove(n)
	if l.count == 0 {
		b.sideOf(n.order.Side).drop(l)
	}
	delete(b.orders, n.order.ID)
	b.release(n)
}


func (b *Book) Best(s market.Side) (market.Price, market.Qty, bool) {
	l := b.sideOf(s).best()
	if l == nil {
		return 0, 0, false
	}
	return l.price, l.qty, true
}


type Level struct {
	Price  market.Price
	Qty    market.Qty
	Orders int
}


func (b *Book) Depth(s market.Side, n int) []Level {
	levels := b.sideOf(s).levels
	out := make([]Level, 0, min(n, len(levels)))
	for i := len(levels) - 1; i >= 0 && len(out) < n; i-- {
		l := levels[i]
		out = append(out, Level{Price: l.price, Qty: l.qty, Orders: l.count})
	}
	return out
}


func (b *Book) Len() int {
	return len(b.orders)
}



func (b *Book) Orders() []market.Order {
	out := make([]market.Order, 0, len(b.orders))
	for _, s := range []*side{&b.bids, &b.asks} {
		for _, l := range s.levels {
			for n := l.head; n != nil; n = n.next {
				out = append(out, n.order)
			}
		}
	}
	return out
}
