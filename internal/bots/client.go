package bots

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/fiston-user/bourse/internal/auth"
	"github.com/fiston-user/bourse/internal/market"
	"github.com/fiston-user/bourse/internal/marketdata"
)


type Client struct {
	base    string
	http    *http.Client
	Sent    atomic.Int64 
	Limited atomic.Int64 
	Trades  atomic.Int64 
}


func NewClient(base string, key auth.Key) *Client {
	t := &auth.Transport{Key: key.ID, Secret: key.Secret}
	return &Client{base: base, http: &http.Client{Transport: t, Timeout: 10 * time.Second}}
}


type Order struct {
	ClientOrderID string `json:"client_order_id"`
	Symbol        string `json:"symbol"`
	Side          string `json:"side"`
	TimeInForce   string `json:"time_in_force"`
	Price         string `json:"price"`
	Qty           int64  `json:"qty"`
	PostOnly      bool   `json:"post_only,omitempty"`
}


type Placed struct {
	OrderID uint64  `json:"order_id"`
	Events  []Event `json:"events"`
}


type Event struct {
	Kind  string `json:"kind"`
	Price string `json:"price"`
	Qty   int64  `json:"qty"`
}


func (p Placed) Rests() bool {
	return slices.ContainsFunc(p.Events, func(e Event) bool { return e.Kind == "rested" })
}


var ErrGone = errors.New("the order isn't in the book")


type StatusError struct {
	Status int
	Msg    string
}

func (e *StatusError) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Msg) }


func (c *Client) Place(ctx context.Context, o Order) (Placed, error) {
	var p Placed
	err := c.do(ctx, http.MethodPost, "/v1/orders", o, &p)
	for _, e := range p.Events {
		if e.Kind == "traded" {
			c.Trades.Add(1)
		}
	}
	return p, err
}


func (c *Client) Cancel(ctx context.Context, symbol string, id uint64) error {
	err := c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/orders/%s/%d", symbol, id), nil, nil)
	if se := (*StatusError)(nil); errors.As(err, &se) && se.Status == http.StatusNotFound {
		return ErrGone
	}
	return err
}


func (c *Client) Holding(ctx context.Context, asset string) (int64, error) {
	var balances []struct{ Asset, Available, Held string }
	if err := c.do(ctx, http.MethodGet, "/v1/balances", nil, &balances); err != nil {
		return 0, err
	}
	for _, b := range balances {
		if b.Asset == asset {
			available, err := strconv.ParseInt(b.Available, 10, 64)
			held, err2 := strconv.ParseInt(b.Held, 10, 64)
			return available + held, errors.Join(err, err2)
		}
	}
	return 0, nil
}



func Best(ctx context.Context, base, symbol string, side market.Side) (market.Price, error) {
	var book marketdata.Message
	if err := get(ctx, base+"/v1/book/"+symbol+"?depth=1", &book); err != nil {
		return 0, err
	}
	levels := book.Bids
	if side == market.Sell {
		levels = book.Asks
	}
	if len(levels) == 0 {
		return 0, nil
	}
	return levels[0].Price, nil
}


func Last(ctx context.Context, base, symbol string) (market.Price, error) {
	var candles []marketdata.Candle
	if err := get(ctx, base+"/v1/candles/"+symbol, &candles); err != nil {
		return 0, err
	}
	if len(candles) == 0 {
		return 0, nil
	}
	return candles[len(candles)-1].Close, nil
}


func get(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("marketdata: %w", errors.Unwrap(err))
	}
	return decode(res, out)
}



func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	for {
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		res, err := c.http.Do(req)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusTooManyRequests {
			c.Sent.Add(1)
			return decode(res, out)
		}
		res.Body.Close()
		c.Limited.Add(1)
		wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(max(wait, 1)) * time.Second):
		}
	}
}


func decode(res *http.Response, out any) error {
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var p struct{ Error string }
		json.NewDecoder(res.Body).Decode(&p)
		return &StatusError{res.StatusCode, p.Error}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}
