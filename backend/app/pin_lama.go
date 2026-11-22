package app

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/scrypt"
)

// cocokPin memeriksa PIN terhadap hash bcrypt, atau hash lama dari laporin (werkzeug: scrypt / pbkdf2:sha256)
// supaya pengguna yang dipindahkan tidak perlu ganti PIN. lama=true → panggil ulang dengan bcrypt setelah login.
func cocokPin(hash, pin string) (ok, lama bool) {
	if strings.HasPrefix(hash, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pin)) == nil, false
	}
	metode, sisa, _ := strings.Cut(hash, "$")
	salt, hexHash, ok2 := strings.Cut(sisa, "$")
	harus, err := hex.DecodeString(hexHash)
	if !ok2 || err != nil {
		return false, false
	}
	p := strings.Split(metode, ":")
	var dapat []byte
	switch {
	case p[0] == "scrypt" && len(p) == 4:
		n, e1 := strconv.Atoi(p[1])
		r, e2 := strconv.Atoi(p[2])
		pp, e3 := strconv.Atoi(p[3])
		if e1 != nil || e2 != nil || e3 != nil || n > 1<<17 || r > 16 || pp > 4 { // batasi biaya: hash rusak tidak boleh menghabiskan RAM
			return false, false
		}
		dapat, err = scrypt.Key([]byte(pin), []byte(salt), n, r, pp, len(harus))
		if err != nil {
			return false, false
		}
	case p[0] == "pbkdf2" && len(p) == 3 && p[1] == "sha256":
		iter, e := strconv.Atoi(p[2])
		if e != nil || iter < 1 || iter > 2_000_000 {
			return false, false
		}
		dapat = pbkdf2.Key([]byte(pin), []byte(salt), iter, len(harus), sha256.New)
	default:
		return false, false
	}
	return subtle.ConstantTimeCompare(dapat, harus) == 1, true
}
