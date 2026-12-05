package auth

import (
	"context"
	"crypto/rand"
	"embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)


//go:embed migrations/*.sql
var Migrations embed.FS


var ErrUnknownKey = errors.New("unknown API key")


type Key struct {
	ID, Account, Secret string
}


type Store struct {
	db *pgxpool.Pool
}

func NewStore(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}


func (s *Store) Lookup(ctx context.Context, id string) (Key, error) {
	k := Key{ID: id}
	var stored string
	err := s.db.QueryRow(ctx,
		`SELECT account, secret FROM api_keys WHERE id = $1 AND revoked_at IS NULL`, id,
	).Scan(&k.Account, &stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return Key{}, ErrUnknownKey
	}
	if err != nil {
		return Key{}, err
	}
	k.Secret, err = decryptSecret(stored)
	if err != nil {
		return Key{}, err
	}
	return k, nil
}


func (s *Store) Create(ctx context.Context, account string) (Key, error) {
	k := Key{ID: "ak_" + rand.Text()[:16], Account: account, Secret: rand.Text()}
	encrypted, err := encryptSecret(k.Secret)
	if err != nil {
		return Key{}, err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO api_keys (id, account, secret) VALUES ($1, $2, $3)`,
		k.ID, k.Account, encrypted)
	if err != nil {
		return Key{}, err
	}
	return k, nil
}
