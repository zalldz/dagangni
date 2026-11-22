package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	qr "github.com/skip2/go-qrcode"
)

// hash dibuat werkzeug (laporin) untuk PIN contoh 482913
const (
	hashScrypt = "scrypt:32768:8:1$v1qT53OMjiZz3HNb$88fca6982374f9b5d571ecfbd4366ef44b05bc43f0c9c2ef158e235eb08c6d8b3f4f199647c6de754aaa890c3f2b5532305c330598aba4c6a934ae22b4ec6cc2"
	hashPbkdf2 = "pbkdf2:sha256:1000$SZ9rOXLVsHj3Rj1f$313e6048409c12bdcdf4b3e5eb01c4d258f3bcb5a4e5d6787f2d40652a8f499e"
)

func TestPinLaporin(t *testing.T) {
	for _, h := range []string{hashScrypt, hashPbkdf2} {
		if ok, lama := cocokPin(h, "482913"); !ok || !lama {
			t.Fatal("PIN benar ditolak", h[:6])
		}
		if ok, _ := cocokPin(h, "482914"); ok {
			t.Fatal("PIN salah diterima", h[:6])
		}
	}
	if ok, _ := cocokPin("scrypt:99999999:8:1$a$00", "1"); ok { // biaya absurd ditolak, tidak menghabiskan RAM
		t.Fatal("hash rusak diterima")
	}
	if ok, _ := cocokPin("md5$x$y", "1"); ok {
		t.Fatal("metode asing diterima")
	}
}

func TestImporLaporin(t *testing.T) {
	srv, hs, _ := siap(t)
	png, _ := qr.Encode("foto", qr.Low, 64)
	data := map[string]any{
		"setting": map[string]string{"toko": "Kopi Boo", "alamat": "Jl. Mawar", "pajak": "0", "lebar": "32", "qris_statis": qrisStatis, "antar": "1", "ongkir": "5000", "diskon_maks": "10", "footer": ""},
		"kasir":   []any{map[string]any{"id": 1, "nama": "zalld", "pin_hash": hashScrypt, "role": "owner", "aktif": 1}},
		"produk": []any{
			map[string]any{"id": 21, "nama": "Ceker Mercon", "harga": 6000, "stok": 18, "aktif": 1, "kategori": "Makanan", "foto": base64.StdEncoding.EncodeToString(png)},
			map[string]any{"id": 22, "nama": "Es Teh", "harga": 4000, "stok": 1, "aktif": 1, "kategori": "Minuman", "foto": nil},
		},
		"orders": []any{
			map[string]any{"id": 7, "ts": "2026-11-22 05:41:38", "kasir": "zalld", "subtotal": 24000, "diskon": 0, "pajak": 0, "total": 24000, "metode": "tunai", "bayar": 24000, "kembali": 0, "status": "selesai", "shift_id": 1, "kunci": "abc12345", "ongkir": 0, "offline": 0},
			map[string]any{"id": 8, "ts": "2026-11-22 05:41:49", "kasir": "zalld", "subtotal": 12000, "diskon": 0, "pajak": 0, "total": 12000, "metode": "qris", "bayar": 12000, "kembali": 0, "status": "selesai", "shift_id": 1, "kunci": nil, "ongkir": 0, "offline": 0},
			map[string]any{"id": 9, "ts": "2026-11-22 06:49:19", "kasir": "budi-lama", "subtotal": 9000, "diskon": nil, "pajak": nil, "total": 9000, "metode": "tunai", "bayar": 10000, "kembali": 1000, "status": "batal", "shift_id": nil, "kunci": nil, "ongkir": nil, "offline": nil},
		},
		"order_item": []any{
			map[string]any{"order_id": 7, "produk_id": 21, "nama": "Ceker Mercon", "harga": 6000, "qty": 4},
			map[string]any{"order_id": 8, "produk_id": 21, "nama": "Ceker Mercon", "harga": 6000, "qty": 2},
			map[string]any{"order_id": 9, "produk_id": 99, "nama": "Menu Lama", "harga": 9000, "qty": 1},
		},
		"shift":     []any{map[string]any{"id": 1, "kasir": "zalld", "buka_ts": "2026-11-13 14:51:46", "modal": 55000, "tutup_ts": "2026-11-22 07:16:05", "kas_hitung": 123000, "kas_sistem": 79000}},
		"transaksi": []any{map[string]any{"ts": "2026-11-22 07:00:00", "jenis": "keluar", "deskripsi": "es batu", "jumlah": 5000}},
		"pesanan":   []any{map[string]any{"kode": "AB12CD", "ts": "2026-11-22 05:30:00", "nama": "Andi", "hp": "0812", "alamat": "Jl. A", "catatan": nil, "items": `[{"id": 21, "qty": 4}]`, "ongkir": 0, "status": "selesai", "order_id": 7, "bayar": "qris"}},
		"audit":     []any{map[string]any{"ts": "2026-11-22 07:14:38", "user": "owner", "aksi": "produk", "detail": "#22 ubah"}},
	}
	isi, _ := json.Marshal(data)
	ctx := context.Background()
	r, err := ImporLaporin(ctx, srv.DB, isi, "kopi-boo")
	if err != nil || !strings.Contains(r, "3 transaksi") || !strings.Contains(r, "1 foto") {
		t.Fatal(r, err)
	}
	if _, err := ImporLaporin(ctx, srv.DB, isi, "kopi-boo"); err == nil {
		t.Fatal("impor ulang ke kode yang sama harus gagal")
	}
	var nToko int
	_ = srv.DB.QueryRow(ctx, `SELECT COUNT(*) FROM toko`).Scan(&nToko)
	if nToko != 1 {
		t.Fatal("impor gagal meninggalkan sisa", nToko)
	}
	if _, err := ImporLaporin(ctx, srv.DB, isi, "Kode Aneh!"); err == nil {
		t.Fatal("kode toko tidak valid harus ditolak")
	}

	// pemilik masuk dengan PIN lama; hash naik ke bcrypt
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/login", map[string]any{"kode_toko": "kopi-boo", "nama": "zalld", "pin": "482913"})
	var h string
	_ = srv.DB.QueryRow(ctx, `SELECT pin_hash FROM pengguna WHERE nama='zalld'`).Scan(&h)
	if !strings.HasPrefix(h, "$2") {
		t.Fatal("hash belum diganti bcrypt")
	}
	o.wajib(200, "/api/logout", map[string]any{})
	o.wajib(200, "/api/login", map[string]any{"kode_toko": "kopi-boo", "nama": "zalld", "pin": "482913"})

	tk := o.wajib(200, "/api/toko", nil)
	if tk["nama"] != "Kopi Boo" || tk["ada_qris"] != true || tk["antar_aktif"] != true || angka(tk["ongkir"]) != 5000 || tk["footer"] != "Terima kasih!" {
		t.Fatal(tk)
	}
	pr := o.wajib(200, "/api/produk?semua=1", nil)["produk"].([]any)
	if len(pr) != 2 || pr[0].(map[string]any)["gambar"] == nil { // produk "Menu Lama" (sudah dihapus di laporin) tidak tampil
		t.Fatal(pr)
	}
	l := o.wajib(200, "/api/laporan?dari=2026-11-22&sampai=2026-11-22", nil)
	if angka(l["omzet"]) != 36000 || angka(l["transaksi"]) != 2 || angka(l["pengeluaran"]) != 5000 {
		t.Fatal(l)
	}
	sh := o.wajib(200, "/api/shift", nil)["shift"].([]any)[0].(map[string]any)
	if angka(sh["modal"]) != 55000 || angka(sh["tunai"]) != 24000 || angka(sh["kas_hitung"]) != 123000 {
		t.Fatal(sh)
	}
	var nMasuk, nAudit int
	_ = srv.DB.QueryRow(ctx, `SELECT COUNT(*) FROM pesanan_masuk WHERE status='selesai' AND pesanan_id IS NOT NULL`).Scan(&nMasuk)
	_ = srv.DB.QueryRow(ctx, `SELECT COUNT(*) FROM audit`).Scan(&nAudit)
	if nMasuk != 1 || nAudit < 2 {
		t.Fatal(nMasuk, nAudit)
	}
	// kunci lama tetap mencegah dobel: HP yang mengirim ulang order laporin tidak membuat transaksi baru
	v := o.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": pr[0].(map[string]any)["id"], "qty": 1}}, "metode": "tunai", "bayar": 99999, "kunci": "abc12345"})
	if angka(v["total"]) != 24000 {
		t.Fatal(v)
	}
}

func TestAlamatLamaLaporin(t *testing.T) {
	srv, _, _ := siap(t)
	srv.KodeLaporin = "jajanan-mama-ali"
	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for asal, tujuan := range map[string]string{
		"/pos/":               "/?toko=jajanan-mama-ali",
		"/pos":                "/?toko=jajanan-mama-ali",
		"/pos/meja/3":         "/pesan/jajanan-mama-ali?meja=3",
		"/pos/meja/abc":       "/pesan/jajanan-mama-ali",
		"/pos/antar":          "/pesan/jajanan-mama-ali",
		"/pos/pesanan/AB12CD": "/lacak/jajanan-mama-ali-ab12cd",
		"/pos/api/me":         "/",
	} {
		res, err := c.Get(hs.URL + asal)
		if err != nil || res.StatusCode != 302 || res.Header.Get("Location") != tujuan {
			t.Fatalf("%s → %v %v (harus %s)", asal, res.StatusCode, res.Header.Get("Location"), tujuan)
		}
	}
	res, _ := c.Get(hs.URL + "/pos/sw.js")
	b, _ := io.ReadAll(res.Body)
	if res.Header.Get("Content-Type") != "text/javascript" || !strings.Contains(string(b), "unregister") {
		t.Fatal("service worker pembersih", res.Header)
	}
	// API Dagangni tetap normal
	if res, _ := c.Get(hs.URL + "/api/sehat"); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
}
