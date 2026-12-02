

package publish

import (
	"cmp"
	"context"
	"hash/fnv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	boursev1 "github.com/fiston-user/bourse/gen/bourse/v1"
	"github.com/fiston-user/bourse/internal/engine"
	"github.com/fiston-user/bourse/internal/journal"
)



const Partitions = 6


func Partition(symbol string) int32 {
	h := fnv.New32a()
	h.Write([]byte(symbol))
	return int32(h.Sum32() % Partitions)
}


type Mark struct{ Input, Seq uint64 }


func (m Mark) Covers(input, seq uint64) bool {
	return input < m.Input || input == m.Input && seq <= m.Seq
}



func Record(topic string, entry journal.Entry, ev engine.Event) (*kgo.Record, error) {
	x := &boursev1.Execution{Symbol: entry.Symbol, Seq: ev.Seq, Input: entry.Seq, Time: entry.Time,
		Kind: boursev1.EventKind(ev.Kind), OrderId: ev.Order, Account: ev.Account, ClientId: ev.ClientID,
		Side: boursev1.Side(ev.Side), Price: int64(ev.Price), Qty: int64(ev.Qty),
		MakerId: ev.Maker, MakerAccount: ev.MakerAccount, MakerClientId: ev.MakerClientID}
	if ev.Err != nil {
		x.Reason = ev.Err.Error()
	}
	value, err := proto.Marshal(x)
	if err != nil {
		return nil, err
	}
	return &kgo.Record{Topic: topic, Partition: Partition(entry.Symbol), Key: []byte(entry.Symbol),
		Value: value, Timestamp: time.Unix(0, entry.Time)}, nil
}


type Producer interface {
	Produce(ctx context.Context, r *kgo.Record, promise func(*kgo.Record, error))
	Flush(ctx context.Context) error
}



type Publisher struct {
	follow *engine.Follower
	out    Producer
	topic  string
	marks  map[int32]Mark 
}

func New(follow *engine.Follower, out Producer, topic string, marks map[int32]Mark) *Publisher {
	return &Publisher{follow: follow, out: out, topic: topic, marks: marks}
}


func (p *Publisher) Run(ctx context.Context) error {
	_, err := p.run(ctx, false)
	return err
}



func (p *Publisher) CatchUp(ctx context.Context) (int, error) {
	return p.run(ctx, true)
}

func (p *Publisher) run(ctx context.Context, catchUp bool) (int, error) {
	ctx, fail := context.WithCancelCause(ctx)
	defer fail(nil)
	delivered := func(_ *kgo.Record, err error) {
		if err != nil {
			fail(err) 
		}
	}
	sent := 0
	for !catchUp || p.follow.Behind() {
		entry, report, err := p.follow.Next(ctx)
		if err != nil {
			return sent, cmp.Or(context.Cause(ctx), err)
		}
		part := Partition(entry.Symbol)
		for _, ev := range report.Events {
			if p.marks[part].Covers(entry.Seq, ev.Seq) {
				continue 
			}
			r, err := Record(p.topic, entry, ev)
			if err != nil {
				return sent, err
			}
			p.out.Produce(ctx, r, delivered)
			sent++
		}
	}
	err := p.out.Flush(ctx)
	return sent, cmp.Or(context.Cause(ctx), err)
}
