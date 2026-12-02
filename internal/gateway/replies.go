package gateway

import (
	"sync"
	"time"

	"github.com/fiston-user/bourse/internal/market"
)



type replies struct {
	ttl time.Duration
	max int
	now func() time.Time

	mu    sync.Mutex
	byKey map[string]*pending
	queue []*pending 
}


type pending struct {
	key    string
	order  market.Order 
	at     time.Time
	done   chan struct{} 
	status int
	body   []byte
}

func newReplies(ttl time.Duration, max int) *replies {
	return &replies{ttl: ttl, max: max, now: time.Now, byKey: map[string]*pending{}}
}


func (rs *replies) claim(key string, o market.Order) (*pending, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	now := rs.now()
	for len(rs.queue) > 0 && now.Sub(rs.queue[0].at) >= rs.ttl {
		rs.forget()
	}
	if p, ok := rs.byKey[key]; ok {
		return p, false
	}
	
	
	if len(rs.queue) >= rs.max {
		rs.forget()
	}
	p := &pending{key: key, order: o, at: now, done: make(chan struct{})}
	rs.byKey[key] = p
	rs.queue = append(rs.queue, p)
	return p, true
}


func (rs *replies) forget() {
	if old := rs.queue[0]; rs.byKey[old.key] == old {
		delete(rs.byKey, old.key)
	}
	rs.queue = rs.queue[1:]
}



func (rs *replies) finish(p *pending, status int, body []byte, keep bool) {
	rs.mu.Lock()
	p.status, p.body = status, body
	if !keep && rs.byKey[p.key] == p {
		delete(rs.byKey, p.key)
	}
	rs.mu.Unlock()
	close(p.done)
}
