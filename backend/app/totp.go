package app

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP (RFC 6238): kode 6 angka berganti tiap 30 detik, sama dengan Google Authenticator / Authy / Microsoft Authenticator.

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func rahasiaTOTP() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b32.EncodeToString(b)
}

func kodeHOTP(rahasia []byte, langkah int64, digit int) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(langkah))
	m := hmac.New(sha1.New, rahasia)
	m.Write(buf[:])
	h := m.Sum(nil)
	o := h[len(h)-1] & 0x0f
	v := binary.BigEndian.Uint32(h[o:o+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < digit; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digit, v%mod)
}

// cekTOTP: cocokkan kode dengan toleransi ±1 langkah (jam HP sedikit meleset). Kembalikan langkah yang cocok
// supaya pemanggil bisa menolak kode yang sama dipakai dua kali.
func cekTOTP(rahasiaB32, kode string, now time.Time) (int64, bool) {
	kode = strings.TrimSpace(strings.ReplaceAll(kode, " ", ""))
	r, err := b32.DecodeString(strings.ToUpper(rahasiaB32))
	if err != nil || len(kode) != 6 {
		return 0, false
	}
	t := now.Unix() / 30
	for _, d := range []int64{0, -1, 1} {
		if subtle.ConstantTimeCompare([]byte(kodeHOTP(r, t+d, 6)), []byte(kode)) == 1 {
			return t + d, true
		}
	}
	return 0, false
}

func uriTOTP(nama, rahasia string) string {
	return fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=Dagangni&algorithm=SHA1&digits=6&period=30",
		url.PathEscape("Dagangni:"+nama), rahasia)
}
