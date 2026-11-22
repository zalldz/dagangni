package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func (k *klien) mentah(path string) (*http.Response, string) {
	k.t.Helper()
	res, err := k.c.Get(k.hs.URL + path)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func angka(v any) int64 { return int64(v.(float64)) }

func cariShift(t *testing.T, o *klien, kasir string) map[string]any {
	t.Helper()
	for _, x := range o.wajib(200, "/api/shift", nil)["shift"].([]any) {
		if m := x.(map[string]any); m["kasir"] == kasir {
			return m
		}
	}
	t.Fatal("shift tidak ketemu")
	return nil
}

// Skenario nyata: modal, jual tunai & QRIS, belanja dari laci, tutup; lalu koreksi salah pilih metode,
// salah catat pengeluaran, dan modal — kas sistem selalu ikut.
func TestShiftDanKoreksi(t *testing.T) {
	_, hs, _ := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Warung Zalld", "nama": "Zalld", "pin": "123456"})
	ceker := o.wajib(200, "/api/produk", map[string]any{"nama": "Ceker Mercon", "harga": 6000, "stok": 50})["id"]
	o.wajib(200, "/api/kasir", map[string]any{"nama": "Sari", "pin": "1111"})
	k := baru(t, hs, "2.2.2.2")
	k.wajib(200, "/api/login", map[string]any{"kode_toko": "warung-zalld", "nama": "Sari", "pin": "1111"})

	k.wajib(400, "/api/shift/buka", map[string]any{"modal": -1})
	k.wajib(200, "/api/shift/buka", map[string]any{"modal": 55000})
	k.wajib(400, "/api/shift/buka", map[string]any{"modal": 1}) // sudah buka
	if me := k.wajib(200, "/api/me", nil); angka(me["shift"].(map[string]any)["modal"]) != 55000 {
		t.Fatal(me)
	}
	jual := func(qty int, metode string) map[string]any {
		return k.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": ceker, "qty": qty}}, "metode": metode, "bayar": 1_000_000})
	}
	jual(4, "tunai")           // 24.000
	qris := jual(2, "qris")    // 12.000 (seharusnya tunai, kasir salah pilih)
	tunai2 := jual(3, "tunai") // 18.000
	k.wajib(200, "/api/kas", map[string]any{"jenis": "keluar", "keterangan": "beli es batu", "jumlah": 5000})
	salahCatat := k.wajib(200, "/api/kas", map[string]any{"jenis": "keluar", "keterangan": "balancing", "jumlah": 1_000_000})["id"]
	o.wajib(200, "/api/kas", map[string]any{"jenis": "keluar", "keterangan": "listrik (dari rekening)", "jumlah": 345000}) // pemilik, tanpa shift: laci tidak berubah
	k.wajib(400, "/api/kas", map[string]any{"jenis": "keluar", "keterangan": "", "jumlah": 1})
	k.wajib(403, "/api/kas/1/hapus", map[string]any{})

	// laci: 55.000 + 42.000 - 5.000 - 1.000.000
	tutup := k.wajib(200, "/api/shift/tutup", map[string]any{"kas": 104000})
	if angka(tutup["kas_sistem"]) != 55000+42000-5000-1000000 {
		t.Fatal(tutup)
	}
	k.wajib(400, "/api/shift/tutup", map[string]any{"kas": 1})

	o.wajib(200, fmt.Sprintf("/api/kas/%v/hapus", salahCatat), map[string]any{})
	o.wajib(200, fmt.Sprintf("/api/pesanan/%v/metode", qris["id"]), map[string]any{"metode": "tunai"})
	o.wajib(400, fmt.Sprintf("/api/pesanan/%v/metode", qris["id"]), map[string]any{"metode": "emas"})
	sh := cariShift(t, o, "Sari")
	if angka(sh["kas_sistem"]) != 55000+54000-5000 || angka(sh["selisih"]) != 104000-104000 || angka(sh["tunai"]) != 54000 || angka(sh["keluar"]) != 5000 {
		t.Fatal(sh)
	}
	o.wajib(200, fmt.Sprintf("/api/shift/%v/koreksi", sh["id"]), map[string]any{"modal": 45000, "kas": 95000})
	if sh = cariShift(t, o, "Sari"); angka(sh["kas_sistem"]) != 94000 || angka(sh["selisih"]) != 1000 {
		t.Fatal(sh)
	}
	o.wajib(200, fmt.Sprintf("/api/pesanan/%v/batal", tunai2["id"]), map[string]any{})
	if sh = cariShift(t, o, "Sari"); angka(sh["kas_sistem"]) != 76000 {
		t.Fatal("batal pesanan harus mengurangi kas shift", sh)
	}

	// koreksi uang dihitung pada shift yang masih buka ditolak
	o.wajib(200, "/api/shift/buka", map[string]any{"modal": 0})
	o.wajib(400, fmt.Sprintf("/api/shift/%v/koreksi", cariShift(t, o, "Zalld")["id"]), map[string]any{"kas": 1})

	// semua koreksi tercatat di audit
	n := 0
	for _, a := range o.wajib(200, "/api/audit", nil)["audit"].([]any) {
		if a.(map[string]any)["aksi"] == "koreksi" {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("koreksi tercatat %d (harus 3)", n)
	}
}

func TestLaporanPengaturanEkspor(t *testing.T) {
	srv, hs, _ := siap(t)
	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Kopi Boo", "nama": "Boo", "pin": "123456"})
	kopi := o.wajib(200, "/api/produk", map[string]any{"nama": "Kopi Susu", "harga": 10000, "stok": 20})["id"]
	jahat := o.wajib(200, "/api/produk", map[string]any{"nama": "=HYPERLINK(\"x\")", "harga": 5000, "stok": 3})["id"]

	o.wajib(400, "/api/toko", map[string]any{"zona": "Europe/Paris"})
	o.wajib(400, "/api/toko", map[string]any{"pajak_persen": 101})
	o.wajib(200, "/api/toko", map[string]any{"pajak_persen": 10, "diskon_maks": 5, "kode": "dibajak"})
	if tk := o.wajib(200, "/api/toko", nil); tk["kode"] != "kopi-boo" || tk["nama"] != "Kopi Boo" || tk["pajak_persen"].(float64) != 10 {
		t.Fatal("kode toko tidak boleh berubah, field lain tetap", tk)
	}

	o.wajib(200, "/api/kasir", map[string]any{"nama": "Sari", "pin": "1111"})
	k := baru(t, hs, "2.2.2.2")
	k.wajib(200, "/api/login", map[string]any{"kode_toko": "kopi-boo", "nama": "Sari", "pin": "1111"})
	beli := map[string]any{"items": []any{map[string]any{"id": kopi, "qty": 2}}, "metode": "qris", "diskon_tipe": "persen", "diskon_nilai": 20}
	if _, v := k.kirim("/api/pesanan", beli); v["error"] != "Diskon di atas 5% perlu PIN pemilik" {
		t.Fatal(v)
	}
	beli["pin_pemilik"] = "000000"
	if _, v := k.kirim("/api/pesanan", beli); v["error"] != "PIN pemilik salah" {
		t.Fatal(v)
	}
	beli["pin_pemilik"] = "123456"
	v := k.wajib(200, "/api/pesanan", beli) // 20.000 - 4.000 + 1.600 pajak
	if v["disetujui"] != "Boo" || angka(v["total"]) != 17600 {
		t.Fatal(v)
	}
	k.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": jahat, "qty": 1}}, "metode": "tunai", "bayar": 5500})
	o.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": kopi, "qty": 1}}, "metode": "tunai", "bayar": 11000})
	o.wajib(200, "/api/kas", map[string]any{"jenis": "keluar", "keterangan": "gula", "jumlah": 50000})
	o.wajib(200, "/api/kas", map[string]any{"jenis": "masuk", "keterangan": "titipan", "jumlah": 20000})

	l := o.wajib(200, "/api/laporan?hari=1", nil)
	if angka(l["transaksi"]) != 3 || angka(l["omzet"]) != 17600+5500+11000 || angka(l["pengeluaran"]) != 50000 || angka(l["bersih"]) != 34100+20000-50000 {
		t.Fatal(l)
	}
	if top := l["terlaris"].([]any)[0].(map[string]any); top["nama"] != "Kopi Susu" || angka(top["jumlah"]) != 3 {
		t.Fatal(l["terlaris"])
	}
	if m := l["menipis"].([]any); len(m) != 1 || angka(m[0].(map[string]any)["jumlah"]) != 2 {
		t.Fatal("stok menipis", m)
	}
	if len(l["per_kasir"].([]any)) != 2 || len(l["per_metode"].([]any)) != 2 || len(l["per_hari"].([]any)) != 1 {
		t.Fatal(l)
	}
	o.wajib(400, "/api/laporan?hari=0", nil)
	o.wajib(400, "/api/laporan?dari=2026-12-01&sampai=2026-11-01", nil)
	k.wajib(403, "/api/laporan", nil)

	res, isi := o.mentah("/api/ekspor.csv?hari=7&jenis=item")
	if res.StatusCode != 200 || !strings.HasPrefix(isi, "\xef\xbb\xbfNo;Tanggal") || !strings.Contains(isi, `'=HYPERLINK`) || res.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatal(res.StatusCode, res.Header, isi)
	}
	if _, isi := o.mentah("/api/ekspor.csv"); strings.Count(isi, "\n") != 4 { // header + 3 transaksi
		t.Fatal(isi)
	}

	// tanggal mengikuti zona toko: 16:30 UTC = 23:30 WIB (tgl 22) tapi 01:30 WIT (tgl 23)
	srv.Sekarang = func() time.Time { return time.Date(2026, 11, 22, 16, 30, 0, 0, time.UTC) }
	if l := o.wajib(200, "/api/laporan", nil); l["dari"] != "2026-11-22" {
		t.Fatal(l["dari"])
	}
	o.wajib(200, "/api/toko", map[string]any{"zona": "Asia/Jayapura"})
	if l := o.wajib(200, "/api/laporan", nil); l["dari"] != "2026-11-23" {
		t.Fatal(l["dari"])
	}
}

func TestIsolasiTahap2(t *testing.T) {
	srv, hs, _ := siap(t)
	a := baru(t, hs, "1.1.1.1")
	a.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Toko A", "nama": "Ani", "pin": "111111"})
	pa := a.wajib(200, "/api/produk", map[string]any{"nama": "Bakso", "harga": 1000, "stok": 5})["id"]
	a.wajib(200, "/api/shift/buka", map[string]any{"modal": 1000})
	oa := a.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": pa, "qty": 1}}, "metode": "qris"})["id"]
	ka := a.wajib(200, "/api/kas", map[string]any{"jenis": "keluar", "keterangan": "rahasia", "jumlah": 777})["id"]
	var sa int64
	if err := srv.DB.QueryRow(context.Background(), `SELECT id FROM shift`).Scan(&sa); err != nil {
		t.Fatal(err)
	}

	b := baru(t, hs, "2.2.2.2")
	b.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Toko B", "nama": "Bima", "pin": "222222"})
	b.wajib(400, fmt.Sprintf("/api/pesanan/%v/metode", oa), map[string]any{"metode": "tunai"})
	b.wajib(400, fmt.Sprintf("/api/kas/%v/hapus", ka), map[string]any{})
	b.wajib(400, fmt.Sprintf("/api/shift/%d/koreksi", sa), map[string]any{"modal": 0})
	if n := len(b.wajib(200, "/api/shift", nil)["shift"].([]any)); n != 0 {
		t.Fatal("toko B melihat shift toko A")
	}
	if n := len(b.wajib(200, "/api/kas", nil)["kas"].([]any)); n != 0 {
		t.Fatal("toko B melihat kas toko A")
	}
	if l := b.wajib(200, "/api/laporan", nil); angka(l["omzet"]) != 0 || angka(l["pengeluaran"]) != 0 {
		t.Fatal("laporan toko B berisi data toko A", l)
	}
	if len(b.wajib(200, "/api/audit", nil)["audit"].([]any)) != 0 {
		t.Fatal("toko B melihat audit toko A")
	}
	if _, isi := b.mentah("/api/ekspor.csv?jenis=item"); strings.Contains(isi, "Bakso") {
		t.Fatal("ekspor toko B berisi data toko A")
	}
}
