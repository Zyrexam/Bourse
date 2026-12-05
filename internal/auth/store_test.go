package auth_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Zyrexam/Bourse/internal/auth"
	"github.com/Zyrexam/Bourse/internal/migrate"
)


func TestStore(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = "postgres://bourse:bourse@localhost:5432/accounts"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, url)
	if err == nil {
		err = db.Ping(ctx)
	}
	if err != nil {
		t.Skipf("Postgres isn't running (make up starts it): %v", err)
	}
	defer db.Close()
	t.Setenv("BOURSE_KEY_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err := migrate.Up(ctx, db, auth.Migrations); err != nil {
		t.Fatal(err)
	}

	store := auth.NewStore(db)
	k, err := store.Create(ctx, "test-account")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.Lookup(ctx, k.ID); err != nil || got != k {
		t.Fatalf("Lookup = %+v, %v, want %+v", got, err, k)
	}
	if _, err := store.Lookup(ctx, "ak_NOT_A_KEY"); !errors.Is(err, auth.ErrUnknownKey) {
		t.Fatalf("Lookup of a key nobody made = %v, want ErrUnknownKey", err)
	}
}
