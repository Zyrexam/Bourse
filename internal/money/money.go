
package money

import (
	"context"
	"embed"
	"errors"
	"math"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Zyrexam/Bourse/internal/ledger"
	"github.com/Zyrexam/Bourse/internal/market"
)

//go:embed migrations/*.sql
var Migrations embed.FS


const Cash = ledger.Cash

var (
	ErrInsufficient = errors.New("not enough available to place this order")
	ErrNoPrice      = errors.New("a market buy has no price to hold cash for: send a limit order with ioc")
	ErrTooBig       = errors.New("price times quantity is too big")
	ErrHeld         = errors.New("this client_order_id already has an order")
	ErrNoHold       = errors.New("no hold for this order")
)


var cents = market.Instrument{Symbol: Cash, Decimals: 2, TickSize: 1}


func Parse(asset, s string) (int64, error) {
	if asset == Cash {
		p, err := cents.ParsePrice(s)
		return int64(p), err
	}
	return strconv.ParseInt(s, 10, 64)
}


func Format(asset string, amount int64) string {
	if asset == Cash {
		return cents.FormatPrice(market.Price(amount))
	}
	return strconv.FormatInt(amount, 10)
}


type Store struct {
	db *pgxpool.Pool
}

func NewStore(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}



func Cost(o market.Order) (asset string, amount int64, err error) {
	if o.Side == market.Sell {
		return o.Symbol, int64(o.Qty), nil
	}
	if o.Type == market.Market {
		return "", 0, ErrNoPrice
	}
	per := perShare(int64(o.Price))
	if int64(o.Qty) > math.MaxInt64/per {
		return "", 0, ErrTooBig
	}
	return Cash, per * int64(o.Qty), nil
}



func perShare(price int64) int64 {
	return price + ledger.Fee(price, ledger.TakerBps)
}



func (s *Store) Hold(ctx context.Context, o market.Order) error {
	asset, amount, err := Cost(o)
	if err != nil {
		return err
	}
	
	tag, err := s.db.Exec(ctx, `WITH taken AS (
			UPDATE balances SET available = available - $3, held = held + $3
			WHERE account = $1 AND asset = $2 AND available >= $3 RETURNING account)
		INSERT INTO holds (account, client_id, symbol, asset, price, amount)
		SELECT account, $4, $5, $2, $6, $3 FROM taken`,
		o.Account, asset, amount, o.ClientID, o.Symbol, o.Price)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" { 
		return ErrHeld
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrInsufficient
	}
	return nil
}


type Balance struct {
	Asset     string
	Available int64
	Held      int64
}


func (s *Store) Balances(ctx context.Context, account string) ([]Balance, error) {
	rows, err := s.db.Query(ctx,
		`SELECT asset, available, held FROM balances WHERE account = $1 ORDER BY asset`, account)
	if err != nil {
		if rows != nil {
			rows.Close()
		}
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Balance])
}


func adjust(ctx context.Context, tx pgx.Tx, account, asset string, available, held int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO balances (account, asset) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		account, asset)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE balances SET available = available + $3, held = held + $4
		WHERE account = $1 AND asset = $2`, account, asset, available, held)
	return err
}
