package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTOTPRFC6238(t *testing.T) {
	r := []byte("12345678901234567890") // vektor uji RFC 6238 (SHA1)
	for detik, harus := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if k := kodeHOTP(r, detik/30, 6); k != harus {
			t.Fatalf("t=%d: %s (harus %s)", detik, k, harus)
		}
	}
	rah := rahasiaTOTP()
	now := time.Unix(1_800_000_000, 0)
	b, _ := b32.DecodeString(rah)
	if l, ok := cekTOTP(rah, kodeHOTP(b, now.Unix()/30-1, 6), now); !ok || l != now.Unix()/30-1 {
		t.Fatal("jam HP telat 30 detik harus tetap diterima")
	}
	if _, ok := cekTOTP(rah, kodeHOTP(b, now.Unix()/30-3, 6), now); ok {
		t.Fatal("kode 90 detik lalu harus ditolak")
	}
	if !strings.HasPrefix(uriTOTP("boo", rah), "otpauth://totp/Dagangni:boo?secret=") {
		t.Fatal(uriTOTP("boo", rah))
	}
}

func TestSuperadmin(t *testing.T) {
	srv, hs, _ := siap(t)
	ctx := context.Background()
	jam := time.Now()
	srv.Sekarang = func() time.Time { return jam }
	maju := func() { jam = jam.Add(30 * time.Second) }

	// toko korban & toko salah daftar
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Jajanan Mama Ali", "nama": "zalld", "pin": "123456"})
	pid := o.wajib(200, "/api/produk", map[string]any{"nama": "Ceker", "harga": 1000, "stok": 9})["id"]
	o.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": pid, "qty": 1}}, "metode": "qris"})
	o.wajib(200, "/api/kasir", map[string]any{"nama": "Sari", "pin": "1111"})
	salah := baru(t, hs, "1.1.1.2")
	salah.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Jajanan Mama Ali", "nama": "zalld", "pin": "654321"})

	// penyiapan dari server
	if _, err := BuatSuperadmin(ctx, srv.DB, "X!"); err == nil {
		t.Fatal("nama tidak valid harus ditolak")
	}
	tok, err := BuatSuperadmin(ctx, srv.DB, "Boo")
	if err != nil {
		t.Fatal(err)
	}
	sa := baru(t, hs, "9.9.9.9")
	sa.wajib(401, "/api/super/toko", nil)
	sa.wajib(404, "/api/super/siapkan?token=salah", nil)
	info := sa.wajib(200, "/api/super/siapkan?token="+url.QueryEscape(tok), nil)
	rah := info["rahasia"].(string)
	if info["nama"] != "boo" || !strings.HasPrefix(info["qr"].(string), "data:image/png;base64,") {
		t.Fatal(info)
	}
	kode := func() string { b, _ := b32.DecodeString(rah); return kodeHOTP(b, jam.Unix()/30, 6) }
	sa.wajib(400, "/api/super/siapkan", map[string]any{"token": tok, "password": "pendek", "kode": kode()})
	sa.wajib(400, "/api/super/siapkan", map[string]any{"token": tok, "password": "kopi susu pagi hari", "kode": "000000"})
	sa.wajib(200, "/api/super/siapkan", map[string]any{"token": tok, "password": "kopi susu pagi hari", "kode": kode()})
	sa.wajib(404, "/api/super/siapkan?token="+url.QueryEscape(tok), nil) // sekali pakai
	if sa.wajib(200, "/api/super/aku", nil)["nama"] != "boo" {
		t.Fatal("tidak masuk setelah penyiapan")
	}

	// masuk: password benar tapi kode yang sama diputar ulang → ditolak; kode baru → masuk
	sa2 := baru(t, hs, "9.9.9.10")
	sa2.wajib(401, "/api/super/masuk", map[string]any{"nama": "boo", "password": "kopi susu pagi hari", "kode": kode()})
	maju()
	sa2.wajib(401, "/api/super/masuk", map[string]any{"nama": "boo", "password": "salah salah salah", "kode": kode()})
	sa2.wajib(200, "/api/super/masuk", map[string]any{"nama": "boo", "password": "kopi susu pagi hari", "kode": kode()})
	// batas: 5 salah dari satu IP
	p := baru(t, hs, "6.6.6.6")
	for i := 0; i < 5; i++ {
		p.wajib(401, "/api/super/masuk", map[string]any{"nama": "boo", "password": "tebak tebak tebak", "kode": "123456"})
	}
	maju()
	p.wajib(429, "/api/super/masuk", map[string]any{"nama": "boo", "password": "kopi susu pagi hari", "kode": kode()})

	// sesi toko tidak bisa membuka API superadmin
	o.wajib(401, "/api/super/toko", nil)

	daftar := sa.wajib(200, "/api/super/toko", nil)["toko"].([]any)
	if len(daftar) != 2 {
		t.Fatal(daftar)
	}
	idAsli, idSalah := daftar[1].(map[string]any)["id"], daftar[0].(map[string]any)["id"]
	if daftar[1].(map[string]any)["transaksi"].(float64) != 1 || daftar[0].(map[string]any)["kode"] != "jajanan-mama-ali-2" {
		t.Fatal(daftar)
	}

	// bekukan: semua HP toko keluar, login & menu publik ditolak; aktifkan lagi
	sa.wajib(200, fmt.Sprintf("/api/super/toko/%v", idAsli), map[string]any{"aksi": "bekukan"})
	o.wajib(401, "/api/me", nil)
	o.wajib(401, "/api/login", map[string]any{"kode_toko": "jajanan-mama-ali", "nama": "zalld", "pin": "123456"})
	baru(t, hs, "").wajib(404, "/api/publik/toko/jajanan-mama-ali/menu", nil)
	sa.wajib(200, fmt.Sprintf("/api/super/toko/%v", idAsli), map[string]any{"aksi": "aktifkan"})
	o.wajib(200, "/api/login", map[string]any{"kode_toko": "jajanan-mama-ali", "nama": "zalld", "pin": "123456"})

	// hapus toko: wajib ketik kode toko + kode 2FA baru
	maju()
	sa.wajib(400, fmt.Sprintf("/api/super/toko/%v", idSalah), map[string]any{"aksi": "hapus", "konfirmasi": "jajanan-mama-ali-2", "kode_2fa": "000000"})
	sa.wajib(400, fmt.Sprintf("/api/super/toko/%v", idSalah), map[string]any{"aksi": "hapus", "konfirmasi": "jajanan-mama-ali", "kode_2fa": kode()})
	maju()
	sa.wajib(200, fmt.Sprintf("/api/super/toko/%v", idSalah), map[string]any{"aksi": "hapus", "konfirmasi": "jajanan-mama-ali-2", "kode_2fa": kode()})
	salah.wajib(401, "/api/me", nil)
	if n := len(sa.wajib(200, "/api/super/toko", nil)["toko"].([]any)); n != 1 {
		t.Fatal("toko salah belum terhapus", n)
	}
	// toko yang ada transaksinya pun bisa dihapus (semua data ikut) — diuji di DB terpisah di bawah

	// pengguna: daftar, reset PIN (2FA), larangan menghapus yang punya riwayat / satu-satunya pemilik
	peng := sa.wajib(200, fmt.Sprintf("/api/super/toko/%v/pengguna", idAsli), nil)["pengguna"].([]any)
	var owner, sari any
	for _, x := range peng {
		m := x.(map[string]any)
		if m["peran"] == "owner" {
			owner = m["id"]
		} else {
			sari = m["id"]
		}
	}
	sa.wajib(400, fmt.Sprintf("/api/super/pengguna/%v", owner), map[string]any{"aksi": "nonaktifkan"})
	maju()
	sa.wajib(400, fmt.Sprintf("/api/super/pengguna/%v", owner), map[string]any{"aksi": "hapus", "kode_2fa": kode()}) // satu-satunya pemilik
	sa.wajib(400, fmt.Sprintf("/api/super/pengguna/%v", sari), map[string]any{"aksi": "reset_pin", "kode_2fa": "111111"})
	maju()
	pin := sa.wajib(200, fmt.Sprintf("/api/super/pengguna/%v", sari), map[string]any{"aksi": "reset_pin", "kode_2fa": kode()})["pin_baru"].(string)
	if len(pin) != 6 {
		t.Fatal(pin)
	}
	baru(t, hs, "3.3.3.3").wajib(200, "/api/login", map[string]any{"kode_toko": "jajanan-mama-ali", "nama": "Sari", "pin": pin})
	maju()
	sa.wajib(200, fmt.Sprintf("/api/super/pengguna/%v", sari), map[string]any{"aksi": "hapus", "kode_2fa": kode()}) // belum punya riwayat
	maju()
	sa.wajib(400, fmt.Sprintf("/api/super/pengguna/%v", owner), map[string]any{"aksi": "hapus", "kode_2fa": kode()})

	// log superadmin mencatat semuanya
	aud := sa.wajib(200, "/api/super/audit", nil)["audit"].([]any)
	gab := ""
	for _, a := range aud {
		gab += a.(map[string]any)["aksi"].(string) + ","
	}
	for _, harus := range []string{"penyiapan", "gagal masuk", "masuk", "bekukan toko", "hapus toko", "reset_pin pengguna", "hapus pengguna"} {
		if !strings.Contains(gab, harus) {
			t.Fatalf("audit tanpa %q: %s", harus, gab)
		}
	}

	// hapus toko yang punya transaksi, shift, kas, foto, pesanan pelanggan: semua ikut terhapus tanpa galat
	o.wajib(200, "/api/shift/buka", map[string]any{"modal": 1})
	o.wajib(200, "/api/kas", map[string]any{"jenis": "keluar", "keterangan": "x", "jumlah": 1})
	maju()
	sa.wajib(200, fmt.Sprintf("/api/super/toko/%v", idAsli), map[string]any{"aksi": "hapus", "konfirmasi": "jajanan-mama-ali", "kode_2fa": kode()})
	var sisa int
	_ = srv.DB.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM pesanan)+(SELECT COUNT(*) FROM pengguna)+(SELECT COUNT(*) FROM produk)+(SELECT COUNT(*) FROM kas)+(SELECT COUNT(*) FROM shift)`).Scan(&sisa)
	if sisa != 0 {
		t.Fatal("sisa data toko terhapus:", sisa)
	}

	// keluar
	sa.wajib(200, "/api/super/keluar", map[string]any{})
	sa.wajib(401, "/api/super/aku", nil)
	// penyiapan ulang (HP 2FA hilang): sesi lama habis, password lama tidak berlaku
	if _, err := BuatSuperadmin(ctx, srv.DB, "boo"); err != nil {
		t.Fatal(err)
	}
	maju()
	sa2.wajib(401, "/api/super/aku", nil)
}
