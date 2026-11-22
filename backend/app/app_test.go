package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Tes memakai database Postgres sungguhan (TEST_DATABASE_URL); skema dikosongkan setiap kali dijalankan.
func siap(t *testing.T) (*Server, *httptest.Server, *[]string) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL kosong")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := Migrasi(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Migrasi(ctx, db); err != nil { // kedua kali: tidak ada yang dijalankan ulang
		t.Fatal(err)
	}
	var mu sync.Mutex
	kabar := &[]string{}
	s := &Server{DB: db, Sekarang: time.Now, Notif: func(_ int64, teks string) { mu.Lock(); *kabar = append(*kabar, teks); mu.Unlock() }}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	return s, hs, kabar
}

type klien struct {
	t  *testing.T
	hs *httptest.Server
	c  *http.Client
	ip string
}

func baru(t *testing.T, hs *httptest.Server, ip string) *klien {
	jar, _ := cookiejar.New(nil)
	return &klien{t, hs, &http.Client{Jar: jar}, ip}
}

// kirim: POST bila body != nil. Kembalikan status dan JSON hasil.
func (k *klien) kirim(path string, body any) (int, map[string]any) {
	k.t.Helper()
	method, rd := "GET", (*bytes.Reader)(nil)
	if body != nil {
		b, _ := json.Marshal(body)
		method, rd = "POST", bytes.NewReader(b)
	}
	var req *http.Request
	if rd != nil {
		req, _ = http.NewRequest(method, k.hs.URL+path, rd)
		req.Header.Set("Content-Type", "application/json")
	} else {
		req, _ = http.NewRequest(method, k.hs.URL+path, nil)
	}
	if k.ip != "" {
		req.Header.Set("CF-Connecting-IP", k.ip)
	}
	res, err := k.c.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	var v map[string]any
	_ = json.NewDecoder(res.Body).Decode(&v)
	return res.StatusCode, v
}

func (k *klien) wajib(kode int, path string, body any) map[string]any {
	k.t.Helper()
	st, v := k.kirim(path, body)
	if st != kode {
		k.t.Fatalf("%s: status %d (harus %d) %v", path, st, kode, v)
	}
	return v
}

func TestDaftarLoginKasir(t *testing.T) {
	_, hs, _ := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(400, "/api/daftar", map[string]any{"nama_toko": "Bakso Pak Budi", "nama": "Budi", "pin": "1234"}) // PIN pemilik min 6
	v := o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Bakso Pak Budi", "nama": "Budi", "pin": "123456"})
	if v["kode_toko"] != "bakso-pak-budi" {
		t.Fatal(v)
	}
	me := o.wajib(200, "/api/me", nil)["pengguna"].(map[string]any)
	if me["peran"] != "owner" || me["nama_toko"] != "Bakso Pak Budi" {
		t.Fatal(me)
	}
	// nama toko sama: kode diberi akhiran
	if v := baru(t, hs, "1.1.1.2").wajib(200, "/api/daftar", map[string]any{"nama_toko": "Bakso Pak Budi", "nama": "X", "pin": "654321"}); v["kode_toko"] != "bakso-pak-budi-2" {
		t.Fatal(v)
	}

	// form biasa (CSRF) ditolak
	res, _ := http.Post(hs.URL+"/api/login", "application/x-www-form-urlencoded", bytes.NewBufferString("a=b"))
	if res.StatusCode != 415 {
		t.Fatal(res.StatusCode)
	}

	o.wajib(400, "/api/kasir", map[string]any{"nama": "Sari", "pin": "12"})
	id := o.wajib(200, "/api/kasir", map[string]any{"nama": "Sari", "pin": "1111"})["id"]
	o.wajib(400, "/api/kasir", map[string]any{"nama": "sari", "pin": "2222"}) // nama sama (beda huruf besar) ditolak

	k := baru(t, hs, "2.2.2.2")
	k.wajib(401, "/api/login", map[string]any{"kode_toko": "bakso-pak-budi", "nama": "Sari", "pin": "0000"})
	k.wajib(200, "/api/login", map[string]any{"kode_toko": "Bakso-Pak-Budi", "nama": "sari", "pin": "1111"}) // kode & nama tidak peka huruf besar
	k.wajib(403, "/api/kasir", nil)
	k.wajib(403, "/api/produk", map[string]any{"nama": "Teh", "harga": 3000})

	// ganti PIN: sesi lama langsung keluar
	o.wajib(200, fmt.Sprintf("/api/kasir/%v", id), map[string]any{"pin": "2222"})
	k.wajib(401, "/api/me", nil)
	k.wajib(200, "/api/login", map[string]any{"kode_toko": "bakso-pak-budi", "nama": "Sari", "pin": "2222"})
	// nonaktifkan: keluar dan tidak bisa login
	o.wajib(200, fmt.Sprintf("/api/kasir/%v", id), map[string]any{"aktif": false})
	k.wajib(401, "/api/me", nil)
	k.wajib(401, "/api/login", map[string]any{"kode_toko": "bakso-pak-budi", "nama": "Sari", "pin": "2222"})

	o.wajib(200, "/api/logout", map[string]any{})
	o.wajib(401, "/api/me", nil)
}

func TestKunciLogin(t *testing.T) {
	s, hs, kabar := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Warung", "nama": "Ani", "pin": "123456"})
	salah := map[string]any{"kode_toko": "warung", "nama": "Ani", "pin": "000000"}
	benar := map[string]any{"kode_toko": "warung", "nama": "Ani", "pin": "123456"}

	// per IP: 5 salah lalu terkunci, walau PIN benar
	p := baru(t, hs, "3.3.3.3")
	for i := 0; i < 5; i++ {
		p.wajib(401, "/api/login", salah)
	}
	p.wajib(429, "/api/login", benar)

	// per akun per hari: IP berganti-ganti dan jendela 5 menit lewat tetap terkunci setelah 20
	if _, err := s.DB.Exec(context.Background(), `DELETE FROM login_gagal`); err != nil {
		t.Fatal(err)
	}
	*kabar = nil
	for i := 0; i < 20; i++ {
		if i == 10 { // jendela 5 menit lewat
			if _, err := s.DB.Exec(context.Background(), `UPDATE login_gagal SET reset = now() - interval '1 second' WHERE k NOT LIKE 'h:%'`); err != nil {
				t.Fatal(err)
			}
		}
		baru(t, hs, fmt.Sprintf("5.5.%d.1", i)).kirim("/api/login", salah)
	}
	if _, err := s.DB.Exec(context.Background(), `UPDATE login_gagal SET reset = now() - interval '1 second' WHERE k NOT LIKE 'h:%'`); err != nil {
		t.Fatal(err)
	}
	baru(t, hs, "5.6.0.1").wajib(429, "/api/login", benar) // HP baru: terkunci 24 jam
	o.wajib(200, "/api/login", benar)                      // HP pemilik yang biasa dipakai tetap bisa
	if len(*kabar) != 2 {
		t.Fatalf("kabar Telegram harus 2 (di 10 dan 20 salah): %v", *kabar)
	}
	// nama yang tidak ada: tidak memicu kabar
	for i := 0; i < 12; i++ {
		baru(t, hs, fmt.Sprintf("4.4.%d.1", i)).kirim("/api/login", map[string]any{"kode_toko": "warung", "nama": "hantu", "pin": "000000"})
	}
	if len(*kabar) != 2 {
		t.Fatal(*kabar)
	}
}

func TestProdukDanKasir(t *testing.T) {
	srv, hs, _ := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Kopi Boo", "nama": "Boo", "pin": "123456"})
	es := o.wajib(200, "/api/produk", map[string]any{"nama": "Es Teh", "harga": 5000, "stok": 10})["id"]
	nasi := o.wajib(200, "/api/produk", map[string]any{"nama": "Nasi Goreng", "harga": 15000, "stok": 3})["id"]
	o.wajib(400, "/api/produk", map[string]any{"nama": "es teh", "harga": 1}) // nama kembar
	o.wajib(400, "/api/produk", map[string]any{"nama": "X", "harga": 0})
	o.wajib(400, "/api/produk", map[string]any{"nama": "X", "harga": 1, "kategori": "Snack"})
	daftar := o.wajib(200, "/api/produk", nil)["produk"].([]any)
	kat := map[string]string{}
	for _, p := range daftar {
		m := p.(map[string]any)
		kat[m["nama"].(string)] = m["kategori"].(string)
	}
	if kat["Es Teh"] != "Minuman" || kat["Nasi Goreng"] != "Makanan" {
		t.Fatal(kat)
	}

	o.wajib(200, "/api/kasir", map[string]any{"nama": "Sari", "pin": "1111"})
	k := baru(t, hs, "2.2.2.2")
	k.wajib(200, "/api/login", map[string]any{"kode_toko": "kopi-boo", "nama": "Sari", "pin": "1111"})

	// pajak 10%, diskon 10% (batas kasir 10%): (5000*2 + 15000) = 25000 - 2500 = 22500 + 2250 = 24750
	// pengaturan toko belum ada endpoint-nya (tahap 2): pajak diset langsung di DB tes
	if _, err := srv.DB.Exec(context.Background(), `UPDATE toko SET pajak_persen=10`); err != nil {
		t.Fatal(err)
	}
	beli := map[string]any{"items": []any{map[string]any{"id": es, "qty": 1}, map[string]any{"id": nasi, "qty": 1}, map[string]any{"id": es, "qty": 1}},
		"diskon_tipe": "persen", "diskon_nilai": 10, "metode": "tunai", "bayar": 30000, "kunci": "hp-sari-0001"}
	v := k.wajib(200, "/api/pesanan", beli)
	if v["subtotal"].(float64) != 25000 || v["diskon"].(float64) != 2500 || v["pajak"].(float64) != 2250 || v["total"].(float64) != 24750 || v["kembali"].(float64) != 5250 {
		t.Fatal(v)
	}
	if v2 := k.wajib(200, "/api/pesanan", beli); v2["id"] != v["id"] { // kiriman ulang (sinkron offline): tidak dobel
		t.Fatal(v2)
	}
	stok := func() map[string]float64 {
		r := map[string]float64{}
		for _, p := range o.wajib(200, "/api/produk?semua=1", nil)["produk"].([]any) {
			m := p.(map[string]any)
			r[m["nama"].(string)] = m["stok"].(float64)
		}
		return r
	}
	if s := stok(); s["Es Teh"] != 8 || s["Nasi Goreng"] != 2 {
		t.Fatal(s)
	}
	beli["kunci"] = "hp-sari-0002"
	beli["diskon_nilai"] = 11
	if _, v := k.kirim("/api/pesanan", beli); v["error"] != "Diskon di atas 10% perlu PIN pemilik" {
		t.Fatal(v)
	}
	k.wajib(400, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": nasi, "qty": 3}}, "metode": "qris"}) // stok tinggal 2
	k.wajib(400, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": nasi, "qty": 1}}, "metode": "tunai", "bayar": 100})
	q := k.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": nasi, "qty": 1}}, "metode": "qris"})
	if q["bayar"] != q["total"] || q["kembali"].(float64) != 0 {
		t.Fatal(q)
	}

	// produk nonaktif tidak bisa dijual
	o.wajib(200, "/api/produk", map[string]any{"id": nasi, "nama": "Nasi Goreng", "harga": 15000, "aktif": false})
	k.wajib(400, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": nasi, "qty": 1}}, "metode": "qris"})

	// riwayat: kasir lihat miliknya, pemilik lihat semua; batal mengembalikan stok
	if n := len(k.wajib(200, "/api/pesanan", nil)["pesanan"].([]any)); n != 2 {
		t.Fatal(n)
	}
	k.wajib(403, fmt.Sprintf("/api/pesanan/%v/batal", v["id"]), map[string]any{})
	o.wajib(200, fmt.Sprintf("/api/pesanan/%v/batal", v["id"]), map[string]any{})
	o.wajib(400, fmt.Sprintf("/api/pesanan/%v/batal", v["id"]), map[string]any{})
	if s := stok(); s["Es Teh"] != 10 || s["Nasi Goreng"] != 2 {
		t.Fatal(s)
	}

	// stok ±, tidak boleh minus; hapus produk: hilang dari daftar, nama bisa dipakai lagi, riwayat tetap
	o.wajib(200, fmt.Sprintf("/api/produk/%v/stok", es), map[string]any{"tambah": -3})
	o.wajib(400, fmt.Sprintf("/api/produk/%v/stok", es), map[string]any{"tambah": -100})
	o.wajib(200, fmt.Sprintf("/api/produk/%v/hapus", es), map[string]any{})
	o.wajib(200, "/api/produk", map[string]any{"nama": "Es Teh", "harga": 6000})
	if items := o.wajib(200, "/api/pesanan", nil)["pesanan"].([]any); len(items) != 2 {
		t.Fatal(items)
	}
}

func TestIsolasiToko(t *testing.T) {
	_, hs, _ := siap(t)
	a := baru(t, hs, "1.1.1.1")
	a.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Toko A", "nama": "Ani", "pin": "111111"})
	pa := a.wajib(200, "/api/produk", map[string]any{"nama": "Rahasia A", "harga": 1000, "stok": 5})["id"]
	oa := a.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": pa, "qty": 1}}, "metode": "qris"})["id"]

	b := baru(t, hs, "2.2.2.2")
	b.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Toko B", "nama": "Bima", "pin": "222222"})
	if n := len(b.wajib(200, "/api/produk?semua=1", nil)["produk"].([]any)); n != 0 {
		t.Fatal("toko B melihat produk toko A")
	}
	if n := len(b.wajib(200, "/api/pesanan", nil)["pesanan"].([]any)); n != 0 {
		t.Fatal("toko B melihat pesanan toko A")
	}
	b.wajib(400, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": pa, "qty": 1}}, "metode": "qris"})
	b.wajib(400, "/api/produk", map[string]any{"id": pa, "nama": "Dibajak", "harga": 1})
	b.wajib(400, fmt.Sprintf("/api/produk/%v/stok", pa), map[string]any{"jadi": 0})
	b.wajib(400, fmt.Sprintf("/api/produk/%v/hapus", pa), map[string]any{})
	b.wajib(400, fmt.Sprintf("/api/pesanan/%v/batal", oa), map[string]any{})
	b.wajib(400, "/api/kasir/1", map[string]any{"pin": "999999"}) // pengguna toko A
	// login silang: akun toko A tidak bisa masuk lewat kode toko B
	baru(t, hs, "3.3.3.3").wajib(401, "/api/login", map[string]any{"kode_toko": "toko-b", "nama": "Ani", "pin": "111111"})
	if p := a.wajib(200, "/api/produk", nil)["produk"].([]any)[0].(map[string]any); p["nama"] != "Rahasia A" || p["stok"].(float64) != 4 {
		t.Fatal(p)
	}
}

// 20 transaksi bersamaan untuk stok 5: tepat 5 berhasil, stok tidak pernah minus.
func TestRebutanStok(t *testing.T) {
	_, hs, _ := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Ramai", "nama": "Rina", "pin": "123456"})
	id := o.wajib(200, "/api/produk", map[string]any{"nama": "Ceker", "harga": 10000, "stok": 5})["id"]
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, _ := o.kirim("/api/pesanan", map[string]any{"items": []any{map[string]any{"id": id, "qty": 1}}, "metode": "qris", "kunci": fmt.Sprintf("rebut-%04d", i)})
			if st == 200 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	stok := o.wajib(200, "/api/produk?semua=1", nil)["produk"].([]any)[0].(map[string]any)["stok"].(float64)
	if ok != 5 || stok != 0 {
		t.Fatalf("berhasil %d (harus 5), stok %v (harus 0)", ok, stok)
	}
}
