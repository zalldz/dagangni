package app

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Produk struct {
	ID       int64   `json:"id"`
	Nama     string  `json:"nama"`
	Harga    int64   `json:"harga"`
	Stok     int     `json:"stok"`
	Kategori string  `json:"kategori"`
	Aktif    bool    `json:"aktif"`
	Gambar   *string `json:"gambar"`
}

const maksUang = 10_000_000_000 // jauh di bawah batas BIGINT, menolak salah ketik yang absurd

var reMinuman = regexp.MustCompile(`(?i)^(es|teh|air|kopi|jus|susu|wedang|jeruk|soda|sirup|milo|thai tea|lemon|cokelat|coklat)\b`)

// TebakKategori: tebakan awal produk baru; pemilik tinggal ganti bila salah.
func TebakKategori(nama string) string {
	if reMinuman.MatchString(strings.TrimSpace(nama)) {
		return "Minuman"
	}
	return "Makanan"
}

func idPath(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, gagal("ID tidak valid")
	}
	return id, nil
}

func (s *Server) produkDaftar(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	semua := p.Peran == "owner" && r.URL.Query().Get("semua") == "1"
	rows, err := s.DB.Query(r.Context(), `SELECT p.id, p.nama, p.harga, p.stok, p.kategori, p.aktif,
		CASE WHEN f.produk_id IS NULL THEN NULL ELSE '/api/foto/' || p.id || '?v=' || substr(md5(f.data), 1, 8) END
		FROM produk p LEFT JOIN produk_foto f ON f.produk_id=p.id
		WHERE p.toko_id=$1 AND NOT p.dihapus AND (p.aktif OR $2) ORDER BY lower(p.nama)`, p.TokoID, semua)
	if err != nil {
		s.salah(w, err)
		return
	}
	daftar, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Produk])
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"produk": daftar})
}

func (s *Server) produkSimpan(w http.ResponseWriter, r *http.Request) {
	var d struct {
		ID       int64
		Nama     string
		Harga    int64
		Stok     int
		Kategori string
		Aktif    *bool
	}
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	nama, err := cekNama(d.Nama, "Nama produk", 40)
	switch {
	case err != nil:
	case d.Harga < 1 || d.Harga > maksUang:
		err = gagal("Harga harus angka rupiah lebih dari 0")
	case d.Kategori != "" && d.Kategori != "Makanan" && d.Kategori != "Minuman":
		err = gagal("Kategori harus Makanan atau Minuman")
	case d.ID == 0 && (d.Stok < 0 || d.Stok > 1_000_000):
		err = gagal("Stok awal tidak valid")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	aktif := d.Aktif == nil || *d.Aktif
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if d.ID == 0 {
			kat := d.Kategori
			if kat == "" {
				kat = TebakKategori(nama)
			}
			if err := tx.QueryRow(ctx, `INSERT INTO produk (toko_id, nama, harga, stok, kategori, aktif) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
				p.TokoID, nama, d.Harga, d.Stok, kat, aktif).Scan(&d.ID); err != nil {
				return err
			}
			return audit(ctx, tx, p, "produk", fmt.Sprintf("tambah #%d %s Rp%d stok %d %s", d.ID, nama, d.Harga, d.Stok, kat))
		}
		// kategori kosong = tidak diubah
		tag, err := tx.Exec(ctx, `UPDATE produk SET nama=$3, harga=$4, aktif=$5, kategori=COALESCE(NULLIF($6,''), kategori)
			WHERE id=$1 AND toko_id=$2 AND NOT dihapus`, d.ID, p.TokoID, nama, d.Harga, aktif, d.Kategori)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return gagal("Produk tidak ada")
		}
		return audit(ctx, tx, p, "produk", fmt.Sprintf("ubah #%d %s Rp%d aktif=%v", d.ID, nama, d.Harga, aktif))
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		err = gagal("Nama produk sudah ada")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]int64{"id": d.ID})
}

// produkStok: {"tambah": n} (boleh minus) atau {"jadi": n}.
func (s *Server) produkStok(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct{ Tambah, Jadi *int }
	if err == nil {
		err = baca(r, &d)
	}
	if err == nil && (d.Tambah == nil) == (d.Jadi == nil) {
		err = gagal("Isi tambah atau jadi")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	var lama, baru int
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT stok FROM produk WHERE id=$1 AND toko_id=$2 AND NOT dihapus FOR UPDATE`, id, p.TokoID).Scan(&lama); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Produk tidak ada")
			}
			return err
		}
		if d.Jadi != nil {
			baru = *d.Jadi
		} else {
			baru = lama + *d.Tambah
		}
		if baru < 0 || baru > 1_000_000 {
			return gagal("Stok tidak boleh minus (sekarang %d)", lama)
		}
		if _, err := tx.Exec(ctx, `UPDATE produk SET stok=$2 WHERE id=$1`, id, baru); err != nil {
			return err
		}
		return audit(ctx, tx, p, "stok", fmt.Sprintf("#%d %d -> %d", id, lama, baru))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]int{"stok": baru})
}

// produkHapus: hilang dari daftar, riwayat penjualan tetap utuh. Nama bisa dipakai lagi.
func (s *Server) produkHapus(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var nama string
		if err := tx.QueryRow(ctx, `UPDATE produk SET dihapus=true, aktif=false WHERE id=$1 AND toko_id=$2 AND NOT dihapus RETURNING nama`,
			id, p.TokoID).Scan(&nama); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Produk tidak ada")
			}
			return err
		}
		return audit(ctx, tx, p, "produk", fmt.Sprintf("hapus #%d %s", id, nama))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}
