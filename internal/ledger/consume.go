package ledger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/Zyrexam/Bourse/internal/obs"
	"github.com/Zyrexam/Bourse/internal/publish"
)


type ApplyFunc func(ctx context.Context, tx pgx.Tx, evs []Event) error




func Consume(ctx context.Context, cl *kgo.Client, db *pgxpool.Pool, apply ApplyFunc,
	log *slog.Logger) error {
	work := context.WithoutCancel(ctx)
	var p progress
	for {
		poll, cancel := context.WithTimeout(ctx, time.Second) 
		fetches := cl.PollRecords(poll, 2000)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := fetches.Err()
		if errors.Is(err, context.DeadlineExceeded) {
			p.idle(log)
			continue
		}
		if err != nil {
			return err
		}
		obs.Lag(fetches)
		evs, err := decode(fetches)
		if err != nil {
			poison.Inc()
			log.Warn("a Kafka record can't be decoded; halting to preserve order", "err", err)
			return err
		}
		start := time.Now()
		if err := applyOrSkip(work, db, evs, apply, log); err != nil {
			return err
		}
		
		if err := cl.CommitUncommittedOffsets(work); err != nil {
			return err
		}
		p.applied(len(evs), start)
	}
}



func ApplyOnce(ctx context.Context, db *pgxpool.Pool, evs []Event, apply ApplyFunc) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		last := map[string]uint64{}
		var fresh []Event
		for _, ev := range evs {
			seq, ok := last[ev.Stream]
			if !ok {
				err := tx.QueryRow(ctx, `SELECT seq FROM applied WHERE stream = $1 FOR UPDATE`,
					ev.Stream).Scan(&seq)
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if ev.Seq > seq+1 {
				return fmt.Errorf("%s jumps from seq %d to %d", ev.Stream, seq, ev.Seq)
			}
			if ev.Seq == seq+1 {
				fresh = append(fresh, ev)
				seq = ev.Seq
			}
			last[ev.Stream] = seq
		}
		if err := apply(ctx, tx, fresh); err != nil {
			return err
		}
		for stream, seq := range last {
			_, err := tx.Exec(ctx, `INSERT INTO applied (stream, seq) VALUES ($1, $2)
				ON CONFLICT (stream) DO UPDATE SET seq = excluded.seq`, stream, seq)
			if err != nil {
				return err
			}
		}
		return nil
	})
}




func applyOrSkip(ctx context.Context, db *pgxpool.Pool, evs []Event, apply ApplyFunc,
	log *slog.Logger) error {
	err := ApplyOnce(ctx, db, evs, apply)
	if !poisoned(err) {
		return err
	}
	for _, ev := range evs {
		err := ApplyOnce(ctx, db, []Event{ev}, apply)
		if poisoned(err) {
			poison.Inc()
			log.Warn("skipped an event that can't be applied", "stream", ev.Stream, "seq", ev.Seq)
			err = ApplyOnce(ctx, db, []Event{ev}, skip) 
		}
		if err != nil {
			return err
		}
	}
	return nil
}


func skip(context.Context, pgx.Tx, []Event) error { return nil }


func poisoned(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23514" 
}

var poison = promauto.NewCounter(prometheus.CounterOpts{
	Name: "bourse_consumer_poison_total",
	Help: "Events skipped because they can't be applied.",
})


func decode(fetches kgo.Fetches) ([]Event, error) {
	var evs []Event
	for r := range fetches.RecordsAll() {
		ev, err := Decode(r)
		if err != nil {
			return nil, fmt.Errorf("%s partition %d offset %d: %w", r.Topic, r.Partition, r.Offset, err)
		}
		evs = append(evs, ev)
	}
	return evs, nil
}


type progress struct {
	n           int
	first, last time.Time
}

func (p *progress) applied(n int, since time.Time) {
	if p.n == 0 {
		p.first = since
	}
	p.n += n
	p.last = time.Now()
}

func (p *progress) idle(log *slog.Logger) {
	if p.n == 0 {
		return
	}
	took := p.last.Sub(p.first)
	log.Info("caught up", "applied", p.n, "took", took.Round(time.Millisecond),
		"per_second", int(float64(p.n)/max(took.Seconds(), 0.001)))
	p.n = 0
}



func EnsureTopics(ctx context.Context, cl *kgo.Client) error {
	if err := publish.EnsureTopic(ctx, cl, Executions); err != nil {
		return err
	}
	forever := map[string]*string{"retention.ms": new("-1")}
	_, err := kadm.NewClient(cl).CreateTopic(ctx, 1, 1, forever, Deposits)
	if errors.Is(err, kerr.TopicAlreadyExists) {
		return nil
	}
	return err
}
