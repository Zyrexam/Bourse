package marketdata

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/coder/websocket"

	boursev1 "github.com/fiston-user/bourse/gen/bourse/v1"
	"github.com/fiston-user/bourse/internal/market"
)


type Feed struct {
	mu      sync.Mutex
	markets map[string]*Market 
	clients map[string]map[*client]struct{}
	log     *slog.Logger
}


func New(log *slog.Logger, instruments ...market.Instrument) *Feed {
	f := &Feed{markets: map[string]*Market{}, clients: map[string]map[*client]struct{}{}, log: log}
	for _, in := range instruments {
		f.markets[in.Symbol] = NewMarket(in)
		f.clients[in.Symbol] = map[*client]struct{}{}
	}
	return f
}


func (f *Feed) Apply(xs []*boursev1.Execution) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range xs {
		m, ok := f.markets[x.GetSymbol()]
		if !ok {
			continue 
		}
		updates, err := m.Apply(x)
		if err != nil {
			return err
		}
		for _, u := range updates {
			if err := f.publish(u); err != nil {
				return err
			}
		}
	}
	return nil
}


type client struct {
	queue chan []byte             
	drop  context.CancelCauseFunc 
}


const queueLen = 8192


const batchLen = 64 << 10

var errTooSlow = errors.New("too slow")


func (f *Feed) publish(u Message) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	for c := range f.clients[u.Symbol] {
		select {
		case c.queue <- b:
		default:
			
			delete(f.clients[u.Symbol], c)
			c.drop(errTooSlow)
		}
	}
	return nil
}



func (f *Feed) subscribe(c *client, sym string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := json.Marshal(f.markets[sym].Snapshot(math.MaxInt))
	if err != nil {
		return err
	}
	c.queue <- b 
	f.clients[sym][c] = struct{}{}
	return nil
}

func (f *Feed) unsubscribe(c *client, sym string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.clients[sym], c)
}


func (f *Feed) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/stream", f.stream)
	mux.HandleFunc("GET /v1/book/{symbol}", f.book)
	mux.HandleFunc("GET /v1/candles/{symbol}", f.candles)
	return mux
}


func (f *Feed) stream(w http.ResponseWriter, r *http.Request) {
	sym := r.URL.Query().Get("symbol")
	if _, ok := f.markets[sym]; !ok {
		http.Error(w, "no such symbol", http.StatusNotFound)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return 
	}
	defer conn.CloseNow()
	
	ctx, drop := context.WithCancelCause(conn.CloseRead(r.Context()))
	c := &client{queue: make(chan []byte, queueLen), drop: drop}
	if err := f.subscribe(c, sym); err != nil {
		return
	}
	defer f.unsubscribe(c, sym)
	var batch []byte
	for err == nil {
		select {
		case b := <-c.queue:
			
			batch = append(batch[:0], '[')
			batch = append(batch, b...)
			for len(c.queue) > 0 && len(batch) < batchLen {
				batch = append(batch, ',')
				batch = append(batch, <-c.queue...)
			}
			batch = append(batch, ']')
			err = conn.Write(ctx, websocket.MessageText, batch)
		case <-ctx.Done():
			err = context.Cause(ctx)
		}
	}
	if errors.Is(context.Cause(ctx), errTooSlow) {
		f.log.Warn("client dropped", "symbol", sym, "reason", "too slow")
		conn.Close(websocket.StatusTryAgainLater, "too slow")
	}
}


func (f *Feed) Clients(sym string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.clients[sym])
}


func (f *Feed) Book(sym string, n int) (Message, bool) {
	m, ok := f.markets[sym]
	if !ok {
		return Message{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	msg := m.Snapshot(n)
	msg.Trades, msg.Candles = nil, nil
	return msg, true
}


func (f *Feed) Candles(sym string) ([]Candle, bool) {
	m, ok := f.markets[sym]
	if !ok {
		return nil, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(m.candles), true
}


func (f *Feed) book(w http.ResponseWriter, r *http.Request) {
	n := 10
	if s := r.URL.Query().Get("depth"); s != "" {
		var err error
		if n, err = strconv.Atoi(s); err != nil || n < 1 {
			http.Error(w, "depth must be a positive number", http.StatusBadRequest)
			return
		}
	}
	msg, ok := f.Book(r.PathValue("symbol"), n)
	if !ok {
		http.Error(w, "no such symbol", http.StatusNotFound)
		return
	}
	reply(w, msg)
}


func (f *Feed) candles(w http.ResponseWriter, r *http.Request) {
	cs, ok := f.Candles(r.PathValue("symbol"))
	if !ok {
		http.Error(w, "no such symbol", http.StatusNotFound)
		return
	}
	reply(w, cs)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
