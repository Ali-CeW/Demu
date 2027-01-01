package pve

import (
	"crypto/rand"
	"crypto/sha512"
	"strconv"
	"strings"
)

const cryptAlphabet = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// HashPassword returns a SHA-512 crypt hash for /etc/shadow on Linux.
func HashPassword(pw string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = cryptAlphabet[b[i]&63]
	}
	return sha512Crypt(pw, string(b), 100000, true), nil
}

func sha512Crypt(pw, salt string, rounds int, showRounds bool) string {
	p, s := []byte(pw), []byte(salt)
	h := sha512.New()
	h.Write(p)
	h.Write(s)
	h.Write(p)
	alt := h.Sum(nil)
	rep := func(src []byte, n int) []byte {
		out := make([]byte, 0, n+64)
		for len(out) < n {
			out = append(out, src...)
		}
		return out[:n]
	}
	h.Reset()
	h.Write(p)
	h.Write(s)
	h.Write(rep(alt, len(p)))
	for n := len(p); n > 0; n >>= 1 {
		if n&1 == 1 {
			h.Write(alt)
		} else {
			h.Write(p)
		}
	}
	a := h.Sum(nil)
	h.Reset()
	for range p {
		h.Write(p)
	}
	ps := rep(h.Sum(nil), len(p))
	h.Reset()
	for i := 0; i < 16+int(a[0]); i++ {
		h.Write(s)
	}
	ss := rep(h.Sum(nil), len(s))
	for i := 0; i < rounds; i++ {
		h.Reset()
		if i&1 == 1 {
			h.Write(ps)
		} else {
			h.Write(a)
		}
		if i%3 != 0 {
			h.Write(ss)
		}
		if i%7 != 0 {
			h.Write(ps)
		}
		if i&1 == 1 {
			h.Write(a)
		} else {
			h.Write(ps)
		}
		a = h.Sum(nil)
	}
	var o strings.Builder
	o.WriteString("$6$")
	if showRounds {
		o.WriteString("rounds=" + strconv.Itoa(rounds) + "$")
	}
	o.WriteString(salt + "$")
	enc := func(x, y, z byte, n int) {
		w := uint(x)<<16 | uint(y)<<8 | uint(z)
		for ; n > 0; n-- {
			o.WriteByte(cryptAlphabet[w&63])
			w >>= 6
		}
	}
	for i, x, y, z := 0, 0, 21, 42; i < 21; i++ {
		enc(a[x], a[y], a[z], 4)
		x, y, z = y+1, z+1, x+1
	}
	enc(0, 0, a[63], 2)
	return o.String()
}
