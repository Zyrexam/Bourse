package book

import "github.com/fiston-user/bourse/internal/market"


func (b *Book) alloc(o market.Order) *node {
	n := b.free
	if n == nil {
		return &node{order: o}
	}
	b.free = n.next
	n.next = nil
	n.order = o
	return n
}


func (b *Book) release(n *node) {
	*n = node{next: b.free}
	b.free = n
}
