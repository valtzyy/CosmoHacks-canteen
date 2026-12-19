// Package pickup creates and checks the codes students show (as a QR) when
// collecting an order.
//
// The code is HMAC-SHA256(secret, order id), truncated to 128 bits and encoded
// as base32. The database stores only SHA-256(code), so a leaked database dump
// cannot be used to collect anyone's food. Because the code is derived from a
// server secret, the server can show it again to the order's owner (for
// example after a page refresh) without ever storing it.
package pickup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base32"
	"strings"

	"github.com/google/uuid"
)

const ShortLen = 6

var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

type Coder struct{ secret []byte }

func NewCoder(secret []byte) *Coder { return &Coder{secret: secret} }

// Code returns the 26-character pickup code for an order.
func (c *Coder) Code(orderID uuid.UUID) string {
	m := hmac.New(sha256.New, c.secret)
	m.Write(orderID[:])
	return enc.EncodeToString(m.Sum(nil)[:16])
}

// Hash is what the database stores and what verification looks up.
func Hash(code string) []byte {
	sum := sha256.Sum256([]byte(Normalize(code)))
	return sum[:]
}

// Short is the last 6 characters, which a vendor can type if the camera fails.
func Short(code string) string {
	code = Normalize(code)
	if len(code) <= ShortLen {
		return code
	}
	return code[len(code)-ShortLen:]
}

// Normalize makes typed codes forgiving: case, spaces and dashes are ignored.
func Normalize(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	code = strings.ReplaceAll(code, " ", "")
	return strings.ReplaceAll(code, "-", "")
}
