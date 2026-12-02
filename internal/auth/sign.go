package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)


const (
	KeyHeader       = "X-Bourse-Key"
	TimestampHeader = "X-Bourse-Timestamp"
	SignatureHeader = "X-Bourse-Signature"
)


func Sign(secret, method, path string, ts int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d\n%s\n%s\n%x", ts, method, path, sha256.Sum256(body))
	return hex.EncodeToString(mac.Sum(nil))
}


func Verify(secret, sig, method, path string, ts int64, body []byte) bool {
	want := Sign(secret, method, path, ts, body)
	return hmac.Equal([]byte(sig), []byte(want))
}
