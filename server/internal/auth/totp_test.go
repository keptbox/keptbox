package auth

import "testing"

// The test vectors of RFC 6238, SHA-1, cut to six digits.
func TestTOTPVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for now, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := hotp(secret, now/totpPeriod); got != want {
			t.Errorf("%d: %s, want %s", now, got, want)
		}
	}
}

func TestCodesOutsideTheWindowFail(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := int64(1111111109)
	step := now / totpPeriod
	for d, ok := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		if got := matchStep(secret, hotp(secret, step+d), now) != 0; got != ok {
			t.Errorf("%d steps away: %v", d, got)
		}
	}
}
