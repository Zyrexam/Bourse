package auth

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"time"
)


type Transport struct {
	Key, Secret string
	Base        http.RoundTripper 
}

func (t *Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil {
			return nil, err
		}
		body = b
	}
	r = r.Clone(r.Context())
	r.Body = io.NopCloser(bytes.NewReader(body))
	ts := time.Now().Unix()
	if v := r.Header.Get(TimestampHeader); v != "" {
		ts, _ = strconv.ParseInt(v, 10, 64) 
	}
	r.Header.Set(KeyHeader, t.Key)
	r.Header.Set(TimestampHeader, strconv.FormatInt(ts, 10))
	r.Header.Set(SignatureHeader, Sign(t.Secret, r.Method, r.URL.RequestURI(), ts, body))
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(r)
}
