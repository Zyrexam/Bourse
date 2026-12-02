package auth

import (
	"context"
	"sync"
	"time"
)

type Cache struct {
	store *Store
	ttl   time.Duration

	mu   sync.Mutex
	keys map[string]cached
}

type cached struct {
	key     Key
	expires time.Time
}


func NewCache(store *Store, ttl time.Duration) *Cache {
	return &Cache{store: store, ttl: ttl, keys: map[string]cached{}}
}


func (c *Cache) Lookup(ctx context.Context, id string) (Key, error) {
	c.mu.Lock()
	e, ok := c.keys[id]
	c.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		return e.key, nil
	}
	k, err := c.store.Lookup(ctx, id)
	if err != nil {
		return Key{}, err
	}
	c.mu.Lock()
	c.keys[id] = cached{k, time.Now().Add(c.ttl)}
	c.mu.Unlock()
	return k, nil
}
