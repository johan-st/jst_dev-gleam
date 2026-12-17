package who

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestPasswordV1(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for _, invalid := range []string{"", "not base64", key + "\n", key[:40], key + "AAAA"} {
		if _, err := newPasswordHasher(invalid); err == nil {
			t.Fatal("invalid pepper accepted")
		}
	}
	h, err := newPasswordHasher(key)
	if err != nil {
		t.Fatal(err)
	}
	const password = "  räksmörgås with spaces  "
	first, err := h.hash(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.hash(password)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.HasPrefix(first, passwordV1) || !h.verify(password, first) || !h.verify(password, second) {
		t.Fatal("expected individually salted, verifiable passwords")
	}
	if _, err := h.hash(""); err == nil || h.verify(strings.TrimSpace(password), first) {
		t.Fatal("empty or changed password accepted")
	}
	for _, invalid := range []string{"", "legacy", first + "$", first[:len(first)-1], strings.Replace(first, "m=65536", "m=999999999", 1)} {
		if h.verify(password, invalid) {
			t.Fatal("malformed or unsupported record accepted")
		}
	}
	h.pepper[0]++
	if h.verify(password, first) {
		t.Fatal("wrong pepper accepted")
	}
}
