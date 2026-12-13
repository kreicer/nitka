// Package totp makes and checks the codes of authenticator apps (RFC 6238:
// HMAC-SHA1, 6 digits, 30-second steps).
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	step   = 30
	digits = 6
	// Codes of the neighbouring steps are accepted too: phone clocks drift.
	skew = 1
)

var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a random secret for an authenticator app.
func NewSecret() []byte {
	b := make([]byte, 20)
	rand.Read(b)
	return b
}

// Text is the secret as people type it into an app.
func Text(secret []byte) string { return enc.EncodeToString(secret) }

// URI is what the QR code holds: apps add the account from it.
func URI(secret []byte, issuer, account string) string {
	q := url.Values{"secret": {Text(secret)}, "issuer": {issuer}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + q.Encode()
}

// Step is the number of the 30-second step at t.
func Step(t time.Time) int64 { return t.Unix() / step }

// Code is the code for a step.
func Code(secret []byte, s int64) string {
	m := hmac.New(sha1.New, secret)
	binary.Write(m, binary.BigEndian, s)
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", digits, n%1_000_000)
}

// Check returns the step the code belongs to near t, or 0 if it fits none.
// The caller keeps the last step used, so that a code works only once.
func Check(secret []byte, code string, t time.Time) int64 {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != digits {
		return 0
	}
	now := Step(t)
	for s := now - skew; s <= now+skew; s++ {
		if hmac.Equal([]byte(Code(secret, s)), []byte(code)) {
			return s
		}
	}
	return 0
}
