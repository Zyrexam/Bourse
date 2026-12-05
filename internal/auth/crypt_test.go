package auth

import "testing"

func TestSecretRoundTrip(t *testing.T) {
	t.Setenv(keyEnv, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	const secret = "s3cret-key-material"
	enc, err := encryptSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	if enc == secret {
		t.Fatal("stored secret equals plaintext")
	}
	got, err := decryptSecret(enc)
	if err != nil {
		t.Fatal(err)
	}
	if got != secret {
		t.Fatalf("decrypt = %q, want %q", got, secret)
	}
}

func TestSecretNeedsKey(t *testing.T) {
	t.Setenv(keyEnv, "")
	if _, err := encryptSecret("x"); err == nil {
		t.Fatal("encryptSecret without a key should fail")
	}
	if _, err := decryptSecret("x"); err == nil {
		t.Fatal("decryptSecret without a key should fail")
	}
}
