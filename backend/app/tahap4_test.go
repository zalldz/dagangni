package app

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	qr "github.com/skip2/go-qrcode"
)

// Contoh QRIS statis + hasil dinamis dari laporin (qris.py) yang sudah dipakai di warung sungguhan: hasil Go harus sama persis.
const (
	qrisStatis = "00020101021126630011ID.DANA.WWW011893600915300000000102150000000000000000303UMI5204581253033605802ID5912WARUNG ZALLD6007JAKARTA61051234062070703A016304A2A9"
	qris24rb   = "00020101021226630011ID.DANA.WWW011893600915300000000102150000000000000000303UMI5204581253033605405240005802ID5912WARUNG ZALLD6007JAKARTA61051234062070703A0163048583"
	qris6rb    = "00020101021226630011ID.DANA.WWW011893600915300000000102150000000000000000303UMI520458125303360540460005802ID5912WARUNG ZALLD6007JAKARTA61051234062070703A016304F910"
)

func TestQRISSamaDenganLaporin(t *testing.T) {
	for nominal, harus := range map[int64]string{24000: qris24rb, 6000: qris6rb} {
		got, err := QRISDinamis(qrisStatis, nominal)
		if err != nil || got != harus {
			t.Fatalf("%d: %v\n%s\n%s", nominal, err, got, harus)
		}
		// dinamis lagi dari hasil dinamis (nominal diganti, bukan ditambah)
		if ulang, _ := QRISDinamis(got, nominal); ulang != harus {
			t.Fatal("ulang", ulang)
		}
	}
	if _, err := QRISDinamis(qrisStatis[:len(qrisStatis)-1]+"0", 1000); err == nil {
		t.Fatal("CRC salah harus ditolak")
	}
	if _, err := QRISDinamis(qrisStatis, 0); err == nil {
		t.Fatal("nominal 0 harus ditolak")
	}
	png, _ := qr.Encode(qrisStatis, qr.Medium, 600)
	if got, err := bacaQRIS(png); err != nil || got != qrisStatis {
		t.Fatal("baca foto QRIS:", err, got)
	}
	if _, err := bacaQRIS([]byte("bukan gambar")); err == nil {
		t.Fatal("bukan gambar harus ditolak")
	}
}

func TestStruk(t *testing.T) {
	o := &Pesanan{ID: 12, Waktu: time.Date(2026, 11, 22, 3, 5, 0, 0, time.UTC), Kasir: "Sari", Subtotal: 16000, Diskon: 1000, Total: 15000,
		Metode: "tunai", Bayar: 20000, Kembali: 5000, Status: "selesai",
		Items: []Item{{Nama: "Ceker Mercon pedas level lima ekstra keju", Harga: 6000, Qty: 2}, {Nama: "Es Teh", Harga: 4000, Qty: 1}}}
	tk := Toko{Nama: "Warung Zalld", Alamat: "Jl. Mawar 1, Jakarta", Footer: "Terima kasih, datang lagi ya!", LebarStruk: 32}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	s := Struk(o, tk, loc)
	for _, b := range strings.Split(s, "\n") {
		if utf8.RuneCountInString(b) > 32 {
			t.Fatalf("baris melebihi kertas 58mm: %q", b)
		}
	}
	for _, harus := range []string{"WARUNG ZALLD", "22/11/26 10:05", "Kasir: Sari", "2 x 6.000", "12.000", "TOTAL", "15.000", "Kembali", "5.000", "Diskon"} {
		if !strings.Contains(s, harus) {
			t.Fatalf("struk tanpa %q:\n%s", harus, s)
		}
	}
	b := ESCPOS("Kopi ☕")
	if string(b[:2]) != "\x1b@" || !strings.Contains(string(b), "Kopi ?") || string(b[len(b)-4:]) != "\x1dV\x41\x10" {
		t.Fatalf("%q", b)
	}
}

func TestQRISTokoDanStrukAPI(t *testing.T) {
	_, hs, kabar := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Warung Zalld", "nama": "Zalld", "pin": "123456"})
	id := o.wajib(200, "/api/produk", map[string]any{"nama": "Ceker", "harga": 6000, "stok": 9})["id"]
	o.wajib(404, "/api/qris.png?nominal=6000", nil) // belum diatur
	o.wajib(400, "/api/toko/qris", map[string]any{"teks": "000201salah"})
	png, _ := qr.Encode(qrisStatis, qr.Medium, 600)
	o.wajib(200, "/api/toko/qris", map[string]any{"gambar": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
	if me := o.wajib(200, "/api/me", nil)["toko"].(map[string]any); me["ada_qris"] != true || me["qris"] != nil {
		t.Fatal("ada_qris harus true dan isi QRIS tidak dikirim", me)
	}
	if len(*kabar) != 1 || !strings.Contains((*kabar)[0], "QRIS toko diubah") {
		t.Fatal(*kabar)
	}
	res, isi := o.mentah("/api/qris.png?nominal=12000")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(isi, "\x89PNG") {
		t.Fatal(res.StatusCode, res.Header)
	}
	o.wajib(400, "/api/qris.png?nominal=0", nil)

	o.wajib(200, "/api/toko", map[string]any{"alamat": "Jl. Mawar 1", "lebar_struk": 48, "rekening": "BCA 123"})
	o.wajib(400, "/api/toko", map[string]any{"lebar_struk": 40})
	if len(*kabar) != 2 { // rekening berubah: pemilik dikabari
		t.Fatal(*kabar)
	}
	v := o.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": id, "qty": 2}}, "metode": "qris"})
	teks := o.wajib(200, fmt.Sprintf("/api/pesanan/%v/struk", v["id"]), nil)["teks"].(string)
	if !strings.Contains(teks, "Jl. Mawar 1") || !strings.Contains(teks, "Bayar (QRIS)") || len(strings.Split(teks, "\n")[0]) > 48 {
		t.Fatal(teks)
	}
	if _, bin := o.mentah(fmt.Sprintf("/api/pesanan/%v/struk.bin", v["id"])); !strings.HasPrefix(bin, "\x1b@") {
		t.Fatal(bin)
	}
	// toko lain tidak bisa membaca struk toko ini
	b := baru(t, hs, "2.2.2.2")
	b.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Lain", "nama": "L", "pin": "222222"})
	b.wajib(400, fmt.Sprintf("/api/pesanan/%v/struk", v["id"]), nil)
	b.wajib(404, "/api/qris.png?nominal=1000", nil)
}
