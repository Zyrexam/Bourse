package money

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	boursev1 "github.com/fiston-user/bourse/gen/bourse/v1"
	"github.com/fiston-user/bourse/internal/ledger"
)





func (s *Store) Apply(ctx context.Context, tx pgx.Tx, evs []ledger.Event) error {
	c := &changes{holds: map[holdKey]*hold{}, balances: map[key]*change{}}
	for _, ev := range evs {
		if err := c.event(ctx, tx, ev); err != nil {
			return err
		}
	}
	return c.apply(ctx, tx)
}


func (c *changes) event(ctx context.Context, tx pgx.Tx, ev ledger.Event) error {
	x := ev.Execution
	switch x.GetKind() {
	case boursev1.EventKind_EVENT_KIND_TRADED:
		taker := holdKey{x.GetAccount(), x.GetClientId()}
		maker := holdKey{x.GetMakerAccount(), x.GetMakerClientId()}
		for _, k := range []holdKey{taker, maker} {
			h, err := c.find(ctx, tx, k)
			if err != nil {
				return err
			}
			if h != nil {
				c.use(h, x.GetQty())
			}
		}
	case boursev1.EventKind_EVENT_KIND_CANCELLED, boursev1.EventKind_EVENT_KIND_REJECTED:
		h, err := c.find(ctx, tx, holdKey{x.GetAccount(), x.GetClientId()})
		if err != nil {
			return err
		}
		if h != nil {
			c.release(h)
		}
	}
	for _, p := range ev.Postings {
		if p.Account != ledger.Bank && p.Account != ledger.Fees {
			c.add(p.Account, p.Asset, p.Amount, 0)
		}
	}
	return nil
}


func (s *Store) Release(ctx context.Context, account, clientID string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		c := &changes{holds: map[holdKey]*hold{}, balances: map[key]*change{}}
		h, err := c.find(ctx, tx, holdKey{account, clientID})
		if err != nil {
			return err
		}
		if h == nil {
			return ErrNoHold
		}
		c.release(h)
		return c.apply(ctx, tx)
	})
}


type hold struct {
	holdKey
	symbol, asset string
	price, amount int64
}


type holdKey struct{ account, clientID string }


type key struct{ account, asset string }


type change struct{ available, held int64 }



type changes struct {
	holds    map[holdKey]*hold
	balances map[key]*change
}


func (c *changes) find(ctx context.Context, tx pgx.Tx, k holdKey) (*hold, error) {
	if k.clientID == "" {
		return nil, nil 
	}
	if h, ok := c.holds[k]; ok {
		return h, nil
	}
	h := &hold{holdKey: k}
	err := tx.QueryRow(ctx, `SELECT symbol, asset, price, amount FROM holds
		WHERE account = $1 AND client_id = $2 FOR UPDATE`, k.account, k.clientID).
		Scan(&h.symbol, &h.asset, &h.price, &h.amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.holds[k] = h
	return h, nil
}


func (c *changes) add(account, asset string, available, held int64) {
	k := key{account, asset}
	if c.balances[k] == nil {
		c.balances[k] = &change{}
	}
	c.balances[k].available += available
	c.balances[k].held += held
}



func (c *changes) use(h *hold, qty int64) {
	part := qty
	if h.asset == Cash {
		part = qty * perShare(h.price)
	}
	h.amount -= part
	c.add(h.account, h.asset, part, -part)
}


func (c *changes) release(h *hold) {
	c.add(h.account, h.asset, h.amount, -h.amount)
	h.amount = 0
}



func (c *changes) apply(ctx context.Context, tx pgx.Tx) error {
	for _, h := range c.holds {
		var err error
		if h.amount == 0 {
			_, err = tx.Exec(ctx, `DELETE FROM holds WHERE account = $1 AND client_id = $2`,
				h.account, h.clientID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE holds SET amount = $3 WHERE account = $1 AND client_id = $2`,
				h.account, h.clientID, h.amount)
		}
		if err != nil {
			return err
		}
	}
	keys := slices.SortedFunc(maps.Keys(c.balances), func(a, b key) int {
		return cmp.Or(cmp.Compare(a.account, b.account), cmp.Compare(a.asset, b.asset))
	})
	for _, k := range keys {
		ch := c.balances[k]
		if err := adjust(ctx, tx, k.account, k.asset, ch.available, ch.held); err != nil {
			return err
		}
	}
	return nil
}
