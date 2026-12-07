package plugin

import (
	"crypto/hmac"
	"crypto/sha256"
	"strings"
	"testing"
)

func TestSHA256AndHMACMatchGos(t *testing.T) {
	for _, n := range []int{0, 1, 55, 56, 63, 64, 65, 119, 120, 200} {
		msg := []byte(strings.Repeat("a", n))
		if sha256Sum(msg) != sha256.Sum256(msg) {
			t.Fatalf("sha256 of %d bytes", n)
		}
		for _, kl := range []int{0, 16, 64, 65, 100} {
			key := []byte(strings.Repeat("k", kl))
			m := hmac.New(sha256.New, key)
			m.Write(msg)
			want := m.Sum(nil)
			got := hmacSHA256(key, msg)
			if string(got[:]) != string(want) {
				t.Fatalf("hmac key %d msg %d", kl, n)
			}
		}
	}
	if !equal8([8]byte{1, 2}, [8]byte{1, 2}) || equal8([8]byte{1}, [8]byte{2}) {
		t.Fatal("equal8")
	}
	var b [1]byte
	if !unhex(b[:], []byte("aF")) || b[0] != 0xaf || unhex(b[:], []byte("zz00")) {
		t.Fatal("unhex")
	}
}
