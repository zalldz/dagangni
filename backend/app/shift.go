package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Shift struct {
	ID        int64      `json:"id"`
	Kasir     string     `json:"kasir"`
	Buka      time.Time  `json:"buka"`
	Tutup     *time.Time `json:"tutup"`
	Modal     int64      `json:"modal"`
	Tunai     int64      `json:"tunai"`      // penjualan tunai selama shift
	Masuk     int64      `json:"masuk"`      // uang manual masuk ke laci
	Keluar    int64      `json:"keluar"`     // belanja dari laci
	KasSistem int64      `json:"kas_sistem"` // modal + tunai + masuk - keluar
	KasHitung *int64     `json:"kas_hitung"` // diisi saat tutup
	Selisih   *int64     `json:"selisih"`    // kas_hitung - kas_sistem
}

// rincianShift dihitung dari data (bukan disimpan), jadi koreksi apa pun langsung tercermin.
const sqlShift = `SELECT s.id, u.nama, s.buka, s.tutup, s.modal,
	COALESCE((SELECT SUM(total) FROM pesanan WHERE shift_id=s.id AND status='selesai' AND metode='tunai'),0),
	COALESCE((SELECT SUM(jumlah) FROM kas WHERE shift_id=s.id AND jenis='masuk'),0),
	COALESCE((SELECT SUM(jumlah) FROM kas WHERE shift_id=s.id AND jenis='keluar'),0),
	s.kas_hitung
	FROM shift s JOIN pengguna u ON u.id=s.pengguna_id`

func scanShift(row pgx.Row) (Shift, error) {
	var x Shift
	err := row.Scan(&x.ID, &x.Kasir, &x.Buka, &x.Tutup, &x.Modal, &x.Tunai, &x.Masuk, &x.Keluar, &x.KasHitung)
	x.KasSistem = x.Modal + x.Tunai + x.Masuk - x.Keluar
	if x.KasHitung != nil {
		sel := *x.KasHitung - x.KasSistem
		x.Selisih = &sel
	}
	return x, err
}

type kueri interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// sinkronShift: simpan ulang kas_sistem shift yang sudah tutup setelah datanya dikoreksi (nilai yang tersimpan = arsip).
func sinkronShift(ctx context.Context, q kueri, shiftID *int64) error {
	if shiftID == nil {
		return nil
	}
	x, err := scanShift(q.QueryRow(ctx, sqlShift+` WHERE s.id=$1`, *shiftID))
	if err != nil {
		return err
	}
	if x.Tutup != nil {
		_, err = q.Exec(ctx, `UPDATE shift SET kas_sistem=$2 WHERE id=$1`, x.ID, x.KasSistem)
	}
	return err
}

func (s *Server) shiftAktif(ctx context.Context, penggunaID int64) (*Shift, error) {
	x, err := scanShift(s.DB.QueryRow(ctx, sqlShift+` WHERE s.pengguna_id=$1 AND s.tutup IS NULL`, penggunaID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &x, err
}

func cekUang(v int64, apa string) error {
	if v < 0 || v > maksUang {
		return gagal("%s harus angka rupiah 0 atau lebih", apa)
	}
	return nil
}

func (s *Server) shiftBuka(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Modal int64 `json:"modal"`
	}
	err := baca(r, &d)
	if err == nil {
		err = cekUang(d.Modal, "Modal awal")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	_, err = s.DB.Exec(r.Context(), `INSERT INTO shift (toko_id, pengguna_id, buka, modal) VALUES ($1,$2,$3,$4)`, p.TokoID, p.ID, s.Sekarang(), d.Modal)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		err = gagal("Shift sudah dibuka")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	x, err := s.shiftAktif(r.Context(), p.ID)
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, x)
}

func (s *Server) shiftTutup(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Kas *int64 `json:"kas"`
	}
	err := baca(r, &d)
	if err == nil && d.Kas == nil {
		err = gagal("Isi jumlah uang di laci")
	}
	if err == nil {
		err = cekUang(*d.Kas, "Uang di laci")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	var x Shift
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `UPDATE shift SET tutup=$2, kas_hitung=$3 WHERE pengguna_id=$1 AND tutup IS NULL RETURNING id`,
			p.ID, s.Sekarang(), *d.Kas).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Tidak ada shift yang terbuka")
			}
			return err
		}
		if err := sinkronShift(ctx, tx, &id); err != nil {
			return err
		}
		x, err = scanShift(tx.QueryRow(ctx, sqlShift+` WHERE s.id=$1`, id))
		return err
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, x)
}

func (s *Server) shiftDaftar(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), sqlShift+` WHERE s.toko_id=$1 ORDER BY s.id DESC LIMIT 60`, penggunaDari(r).TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	defer rows.Close()
	daftar := []Shift{}
	for rows.Next() {
		x, err := scanShift(rows)
		if err != nil {
			s.salah(w, err)
			return
		}
		daftar = append(daftar, x)
	}
	if err := rows.Err(); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"shift": daftar})
}

// shiftKoreksi (pemilik): ubah modal dan/atau uang dihitung saat tutup.
func (s *Server) shiftKoreksi(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct {
		Modal *int64 `json:"modal"`
		Kas   *int64 `json:"kas"`
	}
	if err == nil {
		err = baca(r, &d)
	}
	if err == nil && d.Modal != nil {
		err = cekUang(*d.Modal, "Modal awal")
	}
	if err == nil && d.Kas != nil {
		err = cekUang(*d.Kas, "Uang dihitung")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		lama, err := scanShift(tx.QueryRow(ctx, sqlShift+` WHERE s.id=$1 AND s.toko_id=$2 FOR UPDATE OF s`, id, p.TokoID))
		if errors.Is(err, pgx.ErrNoRows) {
			return gagal("Shift tidak ada")
		}
		if err != nil {
			return err
		}
		if d.Kas != nil && lama.Tutup == nil {
			return gagal("Shift masih buka, uang dihitung diisi saat tutup")
		}
		if _, err := tx.Exec(ctx, `UPDATE shift SET modal=COALESCE($2,modal), kas_hitung=COALESCE($3,kas_hitung) WHERE id=$1`, id, d.Modal, d.Kas); err != nil {
			return err
		}
		if err := sinkronShift(ctx, tx, &id); err != nil {
			return err
		}
		baru, err := scanShift(tx.QueryRow(ctx, sqlShift+` WHERE s.id=$1`, id))
		if err != nil {
			return err
		}
		return audit(ctx, tx, p, "koreksi", fmt.Sprintf("shift #%d %s: modal %d→%d, uang dihitung %s→%s, kas sistem %d→%d",
			id, lama.Kasir, lama.Modal, baru.Modal, rpAtauKosong(lama.KasHitung), rpAtauKosong(baru.KasHitung), lama.KasSistem, baru.KasSistem))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

func rpAtauKosong(v *int64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprint(*v)
}
