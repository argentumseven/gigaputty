package otp

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

// The examples of RFC 6238, appendix B.
func TestCodes(t *testing.T) {
	secret := func(n int) string {
		return base32.StdEncoding.EncodeToString([]byte(strings.Repeat("1234567890", 7)[:n]))
	}
	for _, x := range []struct {
		algo string
		n    int
		at   int64
		want string
	}{
		{"SHA1", 20, 59, "94287082"}, {"SHA256", 32, 59, "46119246"}, {"SHA512", 64, 59, "90693936"},
		{"SHA1", 20, 1111111109, "07081804"}, {"SHA256", 32, 1111111109, "68084774"}, {"SHA512", 64, 1111111109, "25091201"},
		{"SHA1", 20, 20000000000, "65353130"}, {"SHA256", 32, 20000000000, "77737706"}, {"SHA512", 64, 20000000000, "47863826"},
	} {
		k, err := Parse("otpauth://totp/Lab:admin?digits=8&algorithm=" + x.algo + "&secret=" + secret(x.n))
		if err != nil {
			t.Fatal(err)
		}
		if got := k.At(time.Unix(x.at, 0)); got.Text != x.want || got.Until.Unix() <= x.at || got.Until.Unix() > x.at+30 {
			t.Errorf("%s at %d: %+v, want %s", x.algo, x.at, got, x.want)
		}
		if k.Issuer != "Lab" || k.User != "admin" {
			t.Errorf("label: %q %q", k.Issuer, k.User)
		}
	}
	k, err := Parse(" gezd gnbv gy3t qojq gezd gnbv gy3t qojq ")
	if err != nil || k.At(time.Unix(59, 0)).Text != "287082" {
		t.Error("a secret in groups of small letters", err)
	}
}

func TestBadSecrets(t *testing.T) {
	for _, s := range []string{"", "123456", "GEZDGNBV", "not a secret!", "otpauth://hotp/x?secret=GEZDGNBVGY3TQOJQGEZDGNBV", "otpauth://totp/x", "otpauth://totp/x?digits=2&secret=GEZDGNBVGY3TQOJQGEZDGNBV",
		"otpauth://totp/x?algorithm=MD5&secret=GEZDGNBVGY3TQOJQGEZDGNBV", "otpauth://totp/x?period=0&secret=GEZDGNBVGY3TQOJQGEZDGNBV", "otpauth://totp/%zz?secret=GEZDGNBVGY3TQOJQGEZDGNBV"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%q was accepted", s)
		} else if strings.Contains(err.Error(), "GEZDGNBV") {
			t.Errorf("the error shows the secret: %v", err)
		}
	}
}
