package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata" // zona WIB/WITA/WIT tetap ada walau server tanpa tzdata
	"unicode/utf8"
)

type Toko struct {
	Nama        string  `json:"nama"`
	Kode        string  `json:"kode"`
	Zona        string  `json:"zona"`
	PajakPersen float64 `json:"pajak_persen"`
	DiskonMaks  float64 `json:"diskon_maks"`
	Alamat      string  `json:"alamat"`
	Footer      string  `json:"footer"`
	LebarStruk  int     `json:"lebar_struk"`
	Rekening    string  `json:"rekening"`
	AntarAktif  bool    `json:"antar_aktif"`
	Ongkir      int64   `json:"ongkir"`
	MejaAktif   bool    `json:"meja_aktif"`
	QRIS        string  `json:"-"` // diubah lewat /api/toko/qris saja (dicek valid + pemilik dikabari)
	AdaQRIS     bool    `json:"ada_qris"`
}

const kolomToko = `nama, kode, zona, pajak_persen::float8, diskon_maks::float8, alamat, footer, lebar_struk, rekening, antar_aktif, ongkir, meja_aktif, qris_statis`

func scanToko(row interface{ Scan(...any) error }) (Toko, error) {
	var t Toko
	err := row.Scan(&t.Nama, &t.Kode, &t.Zona, &t.PajakPersen, &t.DiskonMaks, &t.Alamat, &t.Footer, &t.LebarStruk, &t.Rekening, &t.AntarAktif, &t.Ongkir, &t.MejaAktif, &t.QRIS)
	t.AdaQRIS = t.QRIS != ""
	return t, err
}

func (t Toko) lokasi() *time.Location {
	loc, err := time.LoadLocation(t.Zona)
	if err != nil {
		return time.UTC
	}
	return loc
}

var namaZona = map[string]string{"Asia/Jakarta": "WIB", "Asia/Makassar": "WITA", "Asia/Jayapura": "WIT"}

func (s *Server) ambilToko(ctx context.Context, id int64) (Toko, error) {
	return scanToko(s.DB.QueryRow(ctx, `SELECT `+kolomToko+` FROM toko WHERE id=$1`, id))
}

// hariIni: tanggal sekarang menurut zona toko (warung di Makassar tutup buku jam 24.00 WITA, bukan WIB).
func (s *Server) hariIni(zona string) time.Time {
	loc, err := time.LoadLocation(zona)
	if err != nil {
		loc = time.UTC
	}
	n := s.Sekarang().In(loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Server) tokoBaca(w http.ResponseWriter, r *http.Request) {
	t, err := s.ambilToko(r.Context(), penggunaDari(r).TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, t)
}

func (s *Server) tokoSimpan(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	lama, err := s.ambilToko(r.Context(), p.TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	d := lama // field yang tidak dikirim tetap seperti semula
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	if d.Nama, err = cekNama(d.Nama, "Nama toko", 40); err == nil {
		switch {
		case namaZona[d.Zona] == "":
			err = gagal("Zona waktu harus WIB, WITA, atau WIT")
		case d.PajakPersen < 0 || d.PajakPersen > 100:
			err = gagal("Pajak 0-100%%")
		case d.DiskonMaks < 0 || d.DiskonMaks > 100:
			err = gagal("Batas diskon kasir 0-100%%")
		case d.LebarStruk != 32 && d.LebarStruk != 48:
			err = gagal("Lebar kertas struk 58mm atau 80mm")
		case utf8.RuneCountInString(d.Alamat) > 120 || utf8.RuneCountInString(d.Footer) > 80 || utf8.RuneCountInString(d.Rekening) > 120:
			err = gagal("Alamat/rekening maks 120 huruf, catatan struk maks 80 huruf")
		case d.Ongkir < 0 || d.Ongkir > maksUang:
			err = gagal("Ongkir tidak valid")
		}
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	// kode toko tidak bisa diganti: dipakai login di semua HP kasir
	if _, err := s.DB.Exec(r.Context(), `UPDATE toko SET nama=$2, zona=$3, pajak_persen=$4, diskon_maks=$5, alamat=$6, footer=$7, lebar_struk=$8,
		rekening=$9, antar_aktif=$10, ongkir=$11, meja_aktif=$12 WHERE id=$1`,
		p.TokoID, d.Nama, d.Zona, d.PajakPersen, d.DiskonMaks, strings.TrimSpace(d.Alamat), strings.TrimSpace(d.Footer), d.LebarStruk,
		strings.TrimSpace(d.Rekening), d.AntarAktif, d.Ongkir, d.MejaAktif); err != nil {
		s.salah(w, err)
		return
	}
	_ = audit(r.Context(), s.DB, p, "pengaturan", fmt.Sprintf("nama %q→%q, zona %s→%s, pajak %g→%g%%, batas diskon %g→%g%%",
		lama.Nama, d.Nama, namaZona[lama.Zona], namaZona[d.Zona], lama.PajakPersen, d.PajakPersen, lama.DiskonMaks, d.DiskonMaks))
	if strings.TrimSpace(d.Rekening) != lama.Rekening && s.Notif != nil { // tujuan uang pelanggan berubah: pemilik wajib tahu
		s.Notif(p.TokoID, fmt.Sprintf("⚠️ Nomor rekening toko diubah oleh %s (IP %s). Bukan Anda? Segera ganti PIN.", p.Nama, ipKlien(r)))
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

// tokoQRIS: {"gambar": "<base64 foto QRIS>"} | {"teks": "000201..."} | {"hapus": true}
func (s *Server) tokoQRIS(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Gambar string `json:"gambar"`
		Teks   string `json:"teks"`
		Hapus  bool   `json:"hapus"`
	}
	err := baca(r, &d)
	qris := ""
	switch {
	case err != nil:
	case d.Hapus:
	case d.Gambar != "":
		var b []byte
		if i := strings.Index(d.Gambar, ","); strings.HasPrefix(d.Gambar, "data:") && i > 0 {
			d.Gambar = d.Gambar[i+1:]
		}
		if b, err = base64.StdEncoding.DecodeString(d.Gambar); err != nil {
			err = gagal("Gambar rusak")
		} else {
			qris, err = bacaQRIS(b)
		}
	default:
		qris = strings.TrimSpace(d.Teks)
		err = cekQRIS(qris)
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	if _, err := s.DB.Exec(r.Context(), `UPDATE toko SET qris_statis=$2 WHERE id=$1`, p.TokoID, qris); err != nil {
		s.salah(w, err)
		return
	}
	ket := "hapus QRIS"
	if qris != "" {
		ket = "ganti QRIS"
	}
	_ = audit(r.Context(), s.DB, p, "pengaturan", ket)
	if s.Notif != nil {
		s.Notif(p.TokoID, fmt.Sprintf("⚠️ QRIS toko diubah oleh %s (IP %s). Semua pembayaran QRIS sekarang ke QR ini. Bukan Anda? Segera ganti PIN.", p.Nama, ipKlien(r)))
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

func (s *Server) auditDaftar(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT waktu, pengguna, aksi, detail FROM audit WHERE toko_id=$1 ORDER BY id DESC LIMIT 200`, penggunaDari(r).TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	defer rows.Close()
	type baris struct {
		Waktu    time.Time `json:"waktu"`
		Pengguna string    `json:"pengguna"`
		Aksi     string    `json:"aksi"`
		Detail   string    `json:"detail"`
	}
	daftar := []baris{}
	for rows.Next() {
		var b baris
		if err := rows.Scan(&b.Waktu, &b.Pengguna, &b.Aksi, &b.Detail); err != nil {
			s.salah(w, err)
			return
		}
		daftar = append(daftar, b)
	}
	if err := rows.Err(); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"audit": daftar})
}
