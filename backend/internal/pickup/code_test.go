package pickup

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
)

func TestCodeIsDeterministicPerOrderAndSecret(t *testing.T) {
	id := uuid.New()
	a := NewCoder([]byte("secret-one-0123456789"))
	b := NewCoder([]byte("secret-two-0123456789"))

	if a.Code(id) != a.Code(id) {
		t.Fatal("same order and secret must give the same code")
	}
	if a.Code(id) == b.Code(id) {
		t.Fatal("different secrets must give different codes")
	}
	if a.Code(id) == a.Code(uuid.New()) {
		t.Fatal("different orders must give different codes")
	}
	if got := len(a.Code(id)); got != 26 {
		t.Fatalf("code length = %d, want 26 (128 bits in base32)", got)
	}
}

func TestHashAndShortAreForgivingToTyping(t *testing.T) {
	code := NewCoder([]byte("secret-one-0123456789")).Code(uuid.New())
	typed := " " + code[:5] + "-" + code[5:] + " "
	if !bytes.Equal(Hash(code), Hash(typed)) {
		t.Fatal("hash must ignore spaces and dashes")
	}
	lower := []byte(code)
	for i, ch := range lower {
		if ch >= 'A' && ch <= 'Z' {
			lower[i] = ch + 32
		}
	}
	if !bytes.Equal(Hash(code), Hash(string(lower))) {
		t.Fatal("hash must ignore case")
	}
	if Short(code) != code[len(code)-6:] {
		t.Fatalf("short = %q, want last 6 chars of %q", Short(code), code)
	}
}
