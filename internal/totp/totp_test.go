package totp

import (
	"strings"
	"testing"
	"time"
)

// The SHA-1 vectors of RFC 6238, appendix B, cut to 6 digits.
func TestCodeMatchesRFC(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := Code(secret, Step(time.Unix(unix, 0))); got != want {
			t.Errorf("at %d: %s, want %s", unix, got, want)
		}
	}
}

func TestCheckAcceptsNeighbouringSteps(t *testing.T) {
	secret := NewSecret()
	now := time.Unix(1_800_000_000, 0)
	s := Step(now)
	for _, d := range []int64{-1, 0, 1} {
		if got := Check(secret, Code(secret, s+d), now); got != s+d {
			t.Errorf("step %+d: got %d", d, got)
		}
	}
	for _, d := range []int64{-2, 2} {
		if got := Check(secret, Code(secret, s+d), now); got != 0 {
			t.Errorf("step %+d accepted", d)
		}
	}
	if Check(secret, "12345", now) != 0 || Check(secret, "abcdef", now) != 0 {
		t.Error("a malformed code was accepted")
	}
	code := Code(secret, s)
	if Check(secret, code[:3]+" "+code[3:], now) != s {
		t.Error("a code with a space was rejected")
	}
}

func TestURI(t *testing.T) {
	secret := []byte("12345678901234567890")
	u := URI(secret, "Nitka", "anna")
	if !strings.HasPrefix(u, "otpauth://totp/Nitka:anna?") || !strings.Contains(u, "secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ") || !strings.Contains(u, "issuer=Nitka") {
		t.Fatal(u)
	}
}
