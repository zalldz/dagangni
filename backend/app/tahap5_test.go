package app

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	qr "github.com/skip2/go-qrcode"
)

func TestPesananPelanggan(t *testing.T) {
	_, hs, kabar := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Bakso Boo", "nama": "Boo", "pin": "123456"})
	bakso := o.wajib(200, "/api/produk", map[string]any{"nama": "Bakso Urat", "harga": 15000, "stok": 10})["id"]
	o.wajib(200, "/api/produk", map[string]any{"nama": "Habis", "harga": 1000, "stok": 0})
	pel := baru(t, hs, "9.9.9.9") // pelanggan, tanpa login

	pel.wajib(404, "/api/publik/toko/tidak-ada/menu", nil)
	m := pel.wajib(200, "/api/publik/toko/bakso-boo/menu", nil)
	if n := len(m["menu"].([]any)); n != 1 { // stok 0 tidak tampil
		t.Fatal(m)
	}
	if _, ada := m["menu"].([]any)[0].(map[string]any)["stok"]; ada {
		t.Fatal("stok tidak boleh dibocorkan ke publik")
	}
	pesan := map[string]any{"meja": 3, "nama": "Andi", "bayar": "tunai", "items": []any{map[string]any{"id": bakso, "qty": 2}}}
	pel.wajib(400, "/api/publik/toko/bakso-boo/pesan", pesan) // meja belum diaktifkan
	o.wajib(200, "/api/toko", map[string]any{"meja_aktif": true, "antar_aktif": true, "ongkir": 5000, "pajak_persen": 10})
	pesan["bayar"] = "qris"
	pel.wajib(400, "/api/publik/toko/bakso-boo/pesan", pesan) // QRIS belum diatur
	pesan["bayar"] = "tunai"
	kodeMeja := pel.wajib(200, "/api/publik/toko/bakso-boo/pesan", pesan)["kode"].(string)
	if len(kodeMeja) < 10 || len(*kabar) != 1 || !strings.Contains((*kabar)[0], "Meja 3") {
		t.Fatal(kodeMeja, *kabar)
	}
	// antar wajib HP + alamat; ongkir ikut
	pel.wajib(400, "/api/publik/toko/bakso-boo/pesan", map[string]any{"nama": "Budi", "bayar": "tunai", "items": []any{map[string]any{"id": bakso, "qty": 1}}})
	png, _ := qr.Encode(qrisStatis, qr.Medium, 600)
	o.wajib(200, "/api/toko/qris", map[string]any{"gambar": base64.StdEncoding.EncodeToString(png)})
	kodeAntar := pel.wajib(200, "/api/publik/toko/bakso-boo/pesan", map[string]any{"nama": "Budi", "hp": "081234567890", "alamat": "Jl. Melati 5 RT 2",
		"bayar": "qris", "items": []any{map[string]any{"id": bakso, "qty": 1}}})["kode"].(string)
	st := pel.wajib(200, "/api/publik/pesanan/"+kodeAntar, nil)["pesanan"].(map[string]any)
	if angka(st["total"]) != 15000+1500+5000 || st["status"] != "baru" || st["id"].(float64) != 0 {
		t.Fatal(st)
	}
	if res, isi := pel.mentah("/api/publik/pesanan/" + kodeAntar + "/qris.png"); res.StatusCode != 200 || !strings.HasPrefix(isi, "\x89PNG") {
		t.Fatal(res.StatusCode)
	}
	pel.wajib(404, "/api/publik/pesanan/"+kodeMeja+"/qris.png", nil) // bayar tunai: tidak ada QR
	pel.wajib(404, "/api/publik/pesanan/tebak-tebakan", nil)

	// kasir: terima → selesaikan di kasir (ongkir ikut, pesanan pelanggan jadi selesai)
	masuk := o.wajib(200, "/api/masuk", nil)["masuk"].([]any)
	if len(masuk) != 2 {
		t.Fatal(masuk)
	}
	var idAntar any
	for _, x := range masuk {
		if x.(map[string]any)["kode"] == kodeAntar {
			idAntar = x.(map[string]any)["id"]
		}
	}
	beli := map[string]any{"items": []any{map[string]any{"id": bakso, "qty": 1}}, "metode": "qris", "masuk_id": idAntar}
	o.wajib(400, "/api/pesanan", beli) // belum diterima
	o.wajib(400, fmt.Sprintf("/api/masuk/%v", idAntar), map[string]any{"status": "diantar"})
	o.wajib(200, fmt.Sprintf("/api/masuk/%v", idAntar), map[string]any{"status": "diproses"})
	o.wajib(200, fmt.Sprintf("/api/masuk/%v", idAntar), map[string]any{"status": "diantar"})
	v := o.wajib(200, "/api/pesanan", beli)
	if angka(v["ongkir"]) != 5000 || angka(v["total"]) != 21500 {
		t.Fatal(v)
	}
	if st := pel.wajib(200, "/api/publik/pesanan/"+kodeAntar, nil)["pesanan"].(map[string]any); st["status"] != "selesai" {
		t.Fatal(st)
	}
	o.wajib(400, "/api/pesanan", map[string]any{"items": beli["items"], "metode": "qris", "masuk_id": idAntar}) // tidak bisa dua kali
	o.wajib(400, fmt.Sprintf("/api/masuk/%v", idAntar), map[string]any{"status": "batal"})

	// rem spam: 6 pesanan per IP per 5 menit
	spam := baru(t, hs, "6.6.6.6")
	for i := 0; i < 6; i++ {
		spam.wajib(200, "/api/publik/toko/bakso-boo/pesan", pesan)
	}
	spam.wajib(429, "/api/publik/toko/bakso-boo/pesan", pesan)

	// toko lain tidak bisa melihat / mengubah pesanan masuk toko ini
	b := baru(t, hs, "2.2.2.2")
	b.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Lain", "nama": "L", "pin": "222222"})
	if len(b.wajib(200, "/api/masuk", nil)["masuk"].([]any)) != 0 {
		t.Fatal("toko lain melihat pesanan masuk")
	}
	b.wajib(400, fmt.Sprintf("/api/masuk/%v", idAntar), map[string]any{"status": "batal"})
	// produk toko lain tidak bisa dipesan lewat halaman toko ini
	pb := b.wajib(200, "/api/produk", map[string]any{"nama": "Rahasia", "harga": 1, "stok": 5})["id"]
	baru(t, hs, "8.8.8.8").wajib(400, "/api/publik/toko/bakso-boo/pesan", map[string]any{"meja": 1, "nama": "X", "bayar": "tunai", "items": []any{map[string]any{"id": pb, "qty": 1}}})
}

func TestFotoProduk(t *testing.T) {
	_, hs, _ := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Foto", "nama": "F", "pin": "123456"})
	id := o.wajib(200, "/api/produk", map[string]any{"nama": "Mie", "harga": 1000, "stok": 1})["id"]
	png, _ := qr.Encode("foto", qr.Low, 64)
	o.wajib(400, fmt.Sprintf("/api/produk/%v/foto", id), map[string]any{"gambar": base64.StdEncoding.EncodeToString([]byte("<svg onload=alert(1)>"))})
	o.wajib(400, fmt.Sprintf("/api/produk/%v/foto", id), map[string]any{"gambar": base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nbukan"))})
	o.wajib(200, fmt.Sprintf("/api/produk/%v/foto", id), map[string]any{"gambar": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
	url := o.wajib(200, "/api/produk", nil)["produk"].([]any)[0].(map[string]any)["gambar"].(string)
	res, isi := baru(t, hs, "").mentah(url) // publik
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") || isi != string(png) {
		t.Fatal(res.StatusCode, res.Header)
	}
	b := baru(t, hs, "2.2.2.2")
	b.wajib(200, "/api/daftar", map[string]any{"nama_toko": "B", "nama": "B", "pin": "222222"})
	b.wajib(400, fmt.Sprintf("/api/produk/%v/foto", id), map[string]any{"hapus": true}) // bukan produknya
	o.wajib(200, fmt.Sprintf("/api/produk/%v/foto", id), map[string]any{"hapus": true})
	if g := o.wajib(200, "/api/produk", nil)["produk"].([]any)[0].(map[string]any)["gambar"]; g != nil {
		t.Fatal(g)
	}
	if res, _ := o.mentah("/api/meja/qr.png?meja=4"); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
}
