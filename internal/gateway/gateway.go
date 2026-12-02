

package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	boursev1 "github.com/fiston-user/bourse/gen/bourse/v1"
	"github.com/fiston-user/bourse/internal/auth"
	"github.com/fiston-user/bourse/internal/market"
	"github.com/fiston-user/bourse/internal/money"
	"github.com/fiston-user/bourse/internal/ratelimit"
)


type Keys interface {
	Lookup(ctx context.Context, id string) (auth.Key, error)
}


type Money interface {
	Hold(ctx context.Context, o market.Order) error
	Release(ctx context.Context, account, clientID string) error
	Balances(ctx context.Context, account string) ([]money.Balance, error)
}


type Server struct {
	engine      boursev1.EngineServiceClient
	keys        Keys
	money       Money
	limits      *ratelimit.Limiter
	replies     *replies
	instruments map[string]market.Instrument
	list        []market.Instrument 
	log         *slog.Logger
	now         func() time.Time
	mux         *http.ServeMux
}


func New(engine boursev1.EngineServiceClient, keys Keys, money Money, limits *ratelimit.Limiter,
	instruments []market.Instrument, log *slog.Logger) *Server {
	s := &Server{
		engine:      engine,
		keys:        keys,
		money:       money,
		limits:      limits,
		replies:     newReplies(10*time.Minute, 100_000),
		instruments: map[string]market.Instrument{},
		list:        instruments,
		log:         log,
		now:         time.Now,
		mux:         http.NewServeMux(),
	}
	for _, in := range instruments {
		s.instruments[in.Symbol] = in
	}
	s.mux.HandleFunc("GET /v1/instruments", s.listInstruments)
	s.mux.Handle("POST /v1/orders", s.private(s.placeOrder))
	s.mux.Handle("DELETE /v1/orders/{symbol}/{id}", s.private(s.cancelOrder))
	s.mux.Handle("GET /v1/balances", s.private(s.listBalances))
	return s
}



func (s *Server) private(h http.HandlerFunc) http.Handler {
	return s.authenticate(s.limit(h))
}


func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := s.now()
	rec := &recorder{ResponseWriter: w, status: http.StatusOK}
	s.mux.ServeHTTP(rec, r)
	
	
	route := cmp.Or(r.Pattern, "unmatched")
	requests.WithLabelValues(route, strconv.Itoa(rec.status)).Inc()
	latency.WithLabelValues(route).Observe(time.Since(start).Seconds())
	took := time.Since(start).Round(time.Microsecond)
	s.log.Debug(r.Method+" "+r.URL.Path, "status", rec.status, "took", took)
}


type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}


type problem struct {
	Error string `json:"error"`
}


func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, problem{msg})
}


func reply(w http.ResponseWriter, status int, v any) {
	status, body := encode(status, v)
	write(w, status, body)
}


func encode(status int, v any) (int, []byte) {
	b, _ := json.Marshal(v)
	return status, b
}


func write(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
}
