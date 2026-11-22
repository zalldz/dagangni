package app

import (
	"context"
	"fmt"
	"net/http"
	"time"
	_ "time/tzdata" // zona WIB/WITA/WIT tetap ada walau server tanpa tzdata
)

type Toko struct {
	Nama        string  `json:"nama"`
	Kode        string  `json:"kode"`
	Zona        string  `json:"zona"`
	PajakPersen float64 `json:"pajak_persen"`
	DiskonMaks  float64 `json:"diskon_maks"`
}

var namaZona = map[string]string{"Asia/Jakarta": "WIB", "Asia/Makassar": "WITA", "Asia/Jayapura": "WIT"}

func (s *Server) ambilToko(ctx context.Context, id int64) (Toko, error) {
	var t Toko
	err := s.DB.QueryRow(ctx, `SELECT nama, kode, zona, pajak_persen::float8, diskon_maks::float8 FROM toko WHERE id=$1`, id).
		Scan(&t.Nama, &t.Kode, &t.Zona, &t.PajakPersen, &t.DiskonMaks)
	return t, err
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
		}
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	// kode toko tidak bisa diganti: dipakai login di semua HP kasir
	if _, err := s.DB.Exec(r.Context(), `UPDATE toko SET nama=$2, zona=$3, pajak_persen=$4, diskon_maks=$5 WHERE id=$1`,
		p.TokoID, d.Nama, d.Zona, d.PajakPersen, d.DiskonMaks); err != nil {
		s.salah(w, err)
		return
	}
	_ = audit(r.Context(), s.DB, p, "pengaturan", fmt.Sprintf("nama %q→%q, zona %s→%s, pajak %g→%g%%, batas diskon %g→%g%%",
		lama.Nama, d.Nama, namaZona[lama.Zona], namaZona[d.Zona], lama.PajakPersen, d.PajakPersen, lama.DiskonMaks, d.DiskonMaks))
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
