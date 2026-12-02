
package engine

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/fiston-user/bourse/internal/book"
	"github.com/fiston-user/bourse/internal/journal"
	"github.com/fiston-user/bourse/internal/market"
)

var (
	ErrInvalid       = errors.New("invalid order")
	ErrUnknownSymbol = errors.New("the engine doesn't trade this symbol")
	ErrNotFound      = errors.New("no resting order with this ID")
	ErrStopped       = errors.New("the engine has stopped")
)


type Kind uint8

const (
	Accepted  Kind = iota + 1 
	Rejected                  
	Traded                    
	Rested                    
	Cancelled                 
)


type Event struct {
	Seq   uint64
	Kind  Kind
	Order uint64 
	Maker uint64 
	Price market.Price
	Qty   market.Qty
	Err   error 

	
	Account, ClientID           string
	Side                        market.Side
	MakerAccount, MakerClientID string
}


type Report struct {
	OrderID uint64
	Events  []Event
}


type command struct {
	order  market.Order
	cancel uint64 
	reply  chan answer
	to     *symbol 
	
	state chan<- bookState
	journaled
}


type journaled struct {
	taken, synced time.Time
	batch         int 
}


type answer struct {
	Report
	err error
	journaled
}


type symbol struct {
	inbox chan command
	book  *book.Book
	seq   uint64 
	id    uint64 
}


const queue = 1024


type Engine struct {
	dir     string 
	symbols map[string]*symbol
	stopped chan struct{} 
	inbox   chan command  
	journal *journal.Writer
	input   uint64 
	err     error  
	every   uint64 
	snapped uint64 
	
	startup Recovery
	
	synced *os.File
}


type Recovery struct {
	Snapshot uint64        
	Replayed int           
	Cut      int64         
	Took     time.Duration 
}


const journalFile = "engine.journal"


const syncedFile = "engine.synced"

const (
	snapshotFile  = "engine.snapshot"
	snapshotEvery = 100_000 
)



func New(dir string, instruments ...market.Instrument) (*Engine, error) {
	start := time.Now()
	e := &Engine{
		dir:     dir,
		symbols: map[string]*symbol{},
		stopped: make(chan struct{}),
		inbox:   make(chan command, queue),
		every:   snapshotEvery,
	}
	for _, in := range instruments {
		e.symbols[in.Symbol] = &symbol{inbox: make(chan command, queue), book: book.New(in)}
	}
	if err := e.restore(); err != nil {
		return nil, fmt.Errorf("loading the snapshot: %w", err)
	}
	j, cut, err := journal.Open(filepath.Join(dir, journalFile), e.replay)
	if err != nil {
		return nil, fmt.Errorf("recovering the journal: %w", err)
	}
	e.journal = j
	
	if err := j.Sync(); err != nil {
		return nil, err
	}
	e.synced, err = os.OpenFile(filepath.Join(dir, syncedFile), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := e.markSynced(); err != nil {
		return nil, err
	}
	e.startup.Cut, e.startup.Took = cut, time.Since(start)
	return e, nil
}


func (e *Engine) replay(entry journal.Entry) error {
	if entry.Seq <= e.input {
		return nil 
	}
	if entry.Seq != e.input+1 {
		return fmt.Errorf("the journal jumps from input %d to %d", e.input, entry.Seq)
	}
	s, ok := e.symbols[entry.Symbol]
	if !ok {
		return fmt.Errorf("input %d is for %s, which this engine doesn't trade", entry.Seq, entry.Symbol)
	}
	e.input = entry.Seq
	s.apply(entry.Cancel, entry.Order)
	e.startup.Replayed++
	return nil
}


func (e *Engine) Recovery() Recovery {
	return e.startup
}



func (e *Engine) Run(ctx context.Context) error {
	defer close(e.stopped)
	var wg sync.WaitGroup
	for _, s := range e.symbols {
		wg.Go(s.run)
	}
	e.record(ctx)
	if e.err == nil && e.input > e.snapped {
		e.err = e.takeSnapshot()
	}
	for _, s := range e.symbols {
		close(s.inbox)
	}
	wg.Wait()
	return errors.Join(e.err, e.journal.Close(), e.synced.Close())
}


func (e *Engine) SnapshotEvery(n uint64) {
	e.every = n
}


func (e *Engine) Snapshot() uint64 {
	return e.snapped
}



func (e *Engine) record(ctx context.Context) {
	var batch []command
	for {
		if e.err == nil && e.input-e.snapped >= e.every {
			e.err = e.takeSnapshot()
		}
		select {
		case c := <-e.inbox:
			batch = append(batch[:0], c)
		case <-ctx.Done():
			return
		}
		
		for len(batch) < queue && len(e.inbox) > 0 {
			batch = append(batch, <-e.inbox)
		}
		taken := time.Now()
		if err := e.write(batch); err != nil {
			for _, c := range batch {
				c.reply <- answer{err: err}
			}
			continue
		}
		synced := time.Now()
		for _, c := range batch {
			c.journaled = journaled{taken, synced, len(batch)}
			c.to.inbox <- c
		}
	}
}


func (e *Engine) write(batch []command) error {
	if e.err != nil {
		return e.err
	}
	start := time.Now()
	for _, c := range batch {
		e.input++
		entry := journal.Entry{Seq: e.input, Time: time.Now().UnixNano(),
			Symbol: c.to.book.Instrument.Symbol, Cancel: c.cancel, Order: c.order}
		if err := e.journal.Append(&entry); err != nil {
			e.err = err
			return err
		}
	}
	if e.err = e.journal.Sync(); e.err == nil {
		e.err = e.markSynced()
	}
	syncs.Observe(time.Since(start).Seconds())
	batches.Observe(float64(len(batch)))
	return e.err
}



func (e *Engine) markSynced() error {
	_, err := e.synced.WriteAt(binary.LittleEndian.AppendUint64(nil, e.input), 0)
	return err
}


func (s *symbol) run() {
	for c := range s.inbox {
		if c.state != nil {
			c.state <- s.state()
			continue
		}
		r := s.apply(c.cancel, c.order)
		orders.WithLabelValues(kind(c), result(r)).Inc()
		c.reply <- answer{Report: r, journaled: c.journaled}
	}
}


func kind(c command) string {
	if c.cancel != 0 {
		return "cancel"
	}
	return [...]string{market.GTC: "gtc", market.IOC: "ioc", market.FOK: "fok"}[c.order.TIF]
}


func result(r Report) string {
	res := "cancelled"
	for _, ev := range r.Events {
		switch ev.Kind {
		case Rejected:
			return "rejected"
		case Rested:
			return "rested"
		case Traded:
			res = "traded"
		}
	}
	return res
}


func (s *symbol) apply(cancel uint64, o market.Order) Report {
	if cancel != 0 {
		return s.cancel(cancel, o.Account)
	}
	return s.submit(o)
}


func (s *symbol) submit(o market.Order) Report {
	s.id++
	o.ID = s.id
	r := Report{OrderID: o.ID}
	res, err := s.book.Submit(o)
	if err != nil {
		s.emit(&r, &o, Event{Kind: Rejected, Err: err})
		return r
	}
	s.emit(&r, &o, Event{Kind: Accepted, Price: o.Price, Qty: o.Qty})
	for _, t := range res.Trades {
		s.emit(&r, &o, Event{Kind: Traded, Maker: t.Maker, Price: t.Price, Qty: t.Qty,
			MakerAccount: t.MakerAccount, MakerClientID: t.MakerClientID})
	}
	for _, m := range res.Removed {
		s.emit(&r, &m, Event{Kind: Cancelled, Price: m.Price, Qty: m.Qty})
	}
	if res.Rested > 0 {
		s.emit(&r, &o, Event{Kind: Rested, Price: o.Price, Qty: res.Rested})
	}
	if res.Cancelled > 0 {
		s.emit(&r, &o, Event{Kind: Cancelled, Qty: res.Cancelled})
	}
	return r
}


func (s *symbol) cancel(id uint64, account string) Report {
	r := Report{OrderID: id}
	o, ok := s.book.Order(id)
	if !ok || o.Account != account {
		s.emit(&r, &market.Order{ID: id, Account: account}, Event{Kind: Rejected, Err: ErrNotFound})
		return r
	}
	s.book.Cancel(id)
	s.emit(&r, &o, Event{Kind: Cancelled, Price: o.Price, Qty: o.Qty})
	return r
}


func (s *symbol) emit(r *Report, o *market.Order, ev Event) {
	s.seq++
	ev.Seq, ev.Order = s.seq, o.ID
	ev.Account, ev.ClientID, ev.Side = o.Account, o.ClientID, o.Side
	r.Events = append(r.Events, ev)
}


func (e *Engine) Submit(ctx context.Context, o market.Order) (Report, error) {
	s, ok := e.symbols[o.Symbol]
	if !ok {
		return Report{}, ErrUnknownSymbol
	}
	if err := o.Validate(s.book.Instrument); err != nil {
		return Report{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return e.send(ctx, s, command{order: o})
}


func (e *Engine) Cancel(ctx context.Context, sym string, id uint64, account string) (Report, error) {
	s, ok := e.symbols[sym]
	if !ok {
		return Report{}, ErrUnknownSymbol
	}
	return e.send(ctx, s, command{cancel: id, order: market.Order{Account: account}})
}


func (e *Engine) send(ctx context.Context, s *symbol, c command) (Report, error) {
	c.to, c.reply = s, make(chan answer, 1)
	sent := time.Now()
	select {
	case e.inbox <- c:
	case <-ctx.Done():
		return Report{}, ctx.Err()
	case <-e.stopped:
		return Report{}, ErrStopped
	}
	select {
	case a := <-c.reply:
		spans(ctx, sent, a)
		return a.Report, a.err
	case <-e.stopped:
	}
	
	select {
	case a := <-c.reply:
		return a.Report, a.err
	default:
		return Report{}, ErrStopped
	}
}


func (e *Engine) Instrument(sym string) (market.Instrument, bool) {
	s, ok := e.symbols[sym]
	if !ok {
		return market.Instrument{}, false
	}
	return s.book.Instrument, true
}


func (e *Engine) Instruments() []market.Instrument {
	out := make([]market.Instrument, 0, len(e.symbols))
	for _, s := range e.symbols {
		out = append(out, s.book.Instrument)
	}
	slices.SortFunc(out, func(a, b market.Instrument) int { return cmp.Compare(a.Symbol, b.Symbol) })
	return out
}

var tracer = otel.Tracer("bourse/engine")



func spans(ctx context.Context, sent time.Time, a answer) {
	if !trace.SpanFromContext(ctx).IsRecording() || a.err != nil {
		return
	}
	span := func(name string, from, to time.Time, attrs ...attribute.KeyValue) {
		_, s := tracer.Start(ctx, name, trace.WithTimestamp(from), trace.WithAttributes(attrs...))
		s.End(trace.WithTimestamp(to))
	}
	span("wait for the journal", sent, a.taken)
	span("journal fsync", a.taken, a.synced, attribute.Int("batch", a.batch))
	span("match", a.synced, time.Now())
}
