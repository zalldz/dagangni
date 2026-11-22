package app

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type Kas struct {
	ID         int64     `json:"id"`
	Waktu      time.Time `json:"waktu"`
	Jenis      string    `json:"jenis"`
	Keterangan string    `json:"keterangan"`
	Jumlah     int64     `json:"jumlah"`
	Oleh       string    `json:"oleh"`
	DariLaci   bool      `json:"dari_laci"` // tercatat saat pencatat sedang buka shift: ikut menghitung laci
}

// kasTambah: siapa pun yang login boleh mencatat (kasir sering belanja es/gas dari laci); semua tercatat atas namanya.
func (s *Server) kasTambah(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Jenis      string `json:"jenis"`
		Keterangan string `json:"keterangan"`
		Jumlah     int64  `json:"jumlah"`
	}
	err := baca(r, &d)
	if err == nil && d.Jenis != "masuk" && d.Jenis != "keluar" {
		err = gagal("Pilih uang masuk atau keluar")
	}
	if err == nil {
		d.Keterangan, err = cekNama(d.Keterangan, "Keterangan", 80)
	}
	if err == nil && (d.Jumlah < 1 || d.Jumlah > maksUang) {
		err = gagal("Jumlah harus angka rupiah lebih dari 0")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	var id int64
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO kas (toko_id, waktu, jenis, keterangan, jumlah, pengguna_id, shift_id)
			VALUES ($1,$2,$3,$4,$5,$6,(SELECT id FROM shift WHERE pengguna_id=$6 AND tutup IS NULL)) RETURNING id`,
			p.TokoID, s.Sekarang(), d.Jenis, d.Keterangan, d.Jumlah, p.ID).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, p, "kas", fmt.Sprintf("catat %s #%d %s Rp%d", d.Jenis, id, d.Keterangan, d.Jumlah))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]int64{"id": id})
}

func (s *Server) kasDaftar(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	dari, sampai, err := s.rentang(r, p.TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	rows, err := s.DB.Query(r.Context(), `SELECT k.id, k.waktu, k.jenis, k.keterangan, k.jumlah, COALESCE(u.nama,'-'), k.shift_id IS NOT NULL
		FROM kas k JOIN toko t ON t.id=k.toko_id LEFT JOIN pengguna u ON u.id=k.pengguna_id
		WHERE k.toko_id=$1 AND (k.waktu AT TIME ZONE t.zona)::date BETWEEN $2 AND $3 ORDER BY k.id DESC`, p.TokoID, dari, sampai)
	if err != nil {
		s.salah(w, err)
		return
	}
	daftar, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Kas])
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"kas": daftar})
}

// kasHapus (pemilik): mis. salah catat. Laci shift yang terkait dihitung ulang.
func (s *Server) kasHapus(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var k Kas
		var shiftID *int64
		if err := tx.QueryRow(ctx, `DELETE FROM kas WHERE id=$1 AND toko_id=$2 RETURNING waktu, jenis, keterangan, jumlah, shift_id`, id, p.TokoID).
			Scan(&k.Waktu, &k.Jenis, &k.Keterangan, &k.Jumlah, &shiftID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Catatan tidak ada")
			}
			return err
		}
		if err := sinkronShift(ctx, tx, shiftID); err != nil {
			return err
		}
		return audit(ctx, tx, p, "koreksi", fmt.Sprintf("hapus %s #%d %s Rp%d (%s)", k.Jenis, id, k.Keterangan, k.Jumlah, k.Waktu.Format(time.DateTime)))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}
