package app

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const stokMenipis = 5

// rentang: ?hari=N (N hari terakhir termasuk hari ini, zona toko) atau ?dari=YYYY-MM-DD&sampai=YYYY-MM-DD. Bawaan: hari ini.
func (s *Server) rentang(r *http.Request, tokoID int64) (dari, sampai time.Time, err error) {
	t, err := s.ambilToko(r.Context(), tokoID)
	if err != nil {
		return
	}
	q := r.URL.Query()
	if q.Get("dari") != "" {
		dari, err = time.Parse(time.DateOnly, q.Get("dari"))
		if err == nil {
			sampai, err = time.Parse(time.DateOnly, q.Get("sampai"))
		}
		if err != nil || sampai.Before(dari) || sampai.Sub(dari) > 366*24*time.Hour {
			return dari, sampai, gagal("Rentang tanggal tidak valid (maks 1 tahun)")
		}
		return dari, sampai, nil
	}
	hari := 1
	if v := q.Get("hari"); v != "" {
		if hari, err = strconv.Atoi(v); err != nil || hari < 1 || hari > 366 {
			return dari, sampai, gagal("Jumlah hari 1-366")
		}
	}
	sampai = s.hariIni(t.Zona)
	return sampai.AddDate(0, 0, -(hari - 1)), sampai, nil
}

type baris struct {
	Nama   string `json:"nama"`
	Jumlah int64  `json:"jumlah"` // banyak transaksi / qty
	Omzet  int64  `json:"omzet"`
}

func kumpul(rows pgx.Rows, err error) ([]baris, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[baris])
}

const filterPesanan = `FROM pesanan o JOIN toko t ON t.id=o.toko_id
	WHERE o.toko_id=$1 AND o.status='selesai' AND (o.waktu AT TIME ZONE t.zona)::date BETWEEN $2 AND $3`

func (s *Server) laporan(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	dari, sampai, err := s.rentang(r, p.TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	ctx := r.Context()
	h := map[string]any{"dari": dari.Format(time.DateOnly), "sampai": sampai.Format(time.DateOnly)}
	var jumlah, omzet, diskon, pajak, masuk, keluar int64
	if err := s.DB.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(total),0), COALESCE(SUM(diskon),0), COALESCE(SUM(pajak),0) `+filterPesanan,
		p.TokoID, dari, sampai).Scan(&jumlah, &omzet, &diskon, &pajak); err != nil {
		s.salah(w, err)
		return
	}
	if err := s.DB.QueryRow(ctx, `SELECT COALESCE(SUM(jumlah) FILTER (WHERE jenis='masuk'),0), COALESCE(SUM(jumlah) FILTER (WHERE jenis='keluar'),0)
		FROM kas k JOIN toko t ON t.id=k.toko_id WHERE k.toko_id=$1 AND (k.waktu AT TIME ZONE t.zona)::date BETWEEN $2 AND $3`,
		p.TokoID, dari, sampai).Scan(&masuk, &keluar); err != nil {
		s.salah(w, err)
		return
	}
	h["transaksi"], h["omzet"], h["diskon"], h["pajak"] = jumlah, omzet, diskon, pajak
	h["uang_masuk_lain"], h["pengeluaran"] = masuk, keluar
	h["bersih"] = omzet + masuk - keluar // uang yang benar-benar bertambah: penjualan + masuk lain - belanja

	for k, q := range map[string]string{
		"per_metode": `SELECT o.metode, COUNT(*), SUM(o.total) ` + filterPesanan + ` GROUP BY o.metode ORDER BY 3 DESC`,
		"per_kasir":  `SELECT u.nama, COUNT(*), SUM(o.total) ` + strings.Replace(filterPesanan, "JOIN toko t", "JOIN pengguna u ON u.id=o.pengguna_id JOIN toko t", 1) + ` GROUP BY u.nama ORDER BY 3 DESC`,
		"terlaris":   `SELECT i.nama, SUM(i.qty), SUM(i.qty*i.harga) ` + strings.Replace(filterPesanan, "FROM pesanan o", "FROM pesanan_item i JOIN pesanan o ON o.id=i.pesanan_id", 1) + ` GROUP BY i.nama ORDER BY 2 DESC LIMIT 10`,
		"per_hari":   `SELECT ((o.waktu AT TIME ZONE t.zona)::date)::text, COUNT(*), SUM(o.total) ` + filterPesanan + ` GROUP BY 1 ORDER BY 1`,
	} {
		if h[k], err = kumpul(s.DB.Query(ctx, q, p.TokoID, dari, sampai)); err != nil {
			s.salah(w, err)
			return
		}
	}
	if h["menipis"], err = kumpul(s.DB.Query(ctx, `SELECT nama, stok, 0 FROM produk WHERE toko_id=$1 AND aktif AND NOT dihapus AND stok <= $2 ORDER BY stok, lower(nama)`,
		p.TokoID, stokMenipis)); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, h)
}

// selCSV: teks yang diawali = + - @ dianggap rumus oleh Excel (bisa menjalankan perintah): diberi petik di depan.
func selCSV(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// ekspor: CSV untuk Excel (pemisah ; dan BOM UTF-8 agar huruf & angka rapi di Excel Indonesia).
func (s *Server) ekspor(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	dari, sampai, err := s.rentang(r, p.TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	item := r.URL.Query().Get("jenis") == "item"
	jenis := "transaksi"
	if item {
		jenis = "rincian-produk"
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s-%s_%s.csv"`, p.KodeToko, jenis, dari.Format("20060102"), sampai.Format("20060102")))
	if err := s.tulisCSV(r.Context(), w, p.TokoID, dari, sampai, item); err != nil {
		slog.Error("ekspor", "err", err) // header sudah terkirim: file terpotong lebih jujur daripada data salah
	}
}

func (s *Server) tulisCSV(ctx context.Context, w io.Writer, tokoID int64, dari, sampai time.Time, item bool) error {
	t, err := s.ambilToko(ctx, tokoID)
	if err != nil {
		return err
	}
	loc := t.lokasi()
	q := `SELECT o.id, o.waktu, u.nama, o.metode, o.status, o.subtotal, o.diskon, o.pajak, o.total, NULL::text, NULL::int, NULL::bigint `
	if item {
		q = `SELECT o.id, o.waktu, u.nama, o.metode, o.status, 0::bigint, 0::bigint, 0::bigint, 0::bigint, i.nama, i.qty, i.harga `
	}
	q += `FROM pesanan o JOIN pengguna u ON u.id=o.pengguna_id JOIN toko t ON t.id=o.toko_id `
	if item {
		q += `JOIN pesanan_item i ON i.pesanan_id=o.id `
	}
	q += `WHERE o.toko_id=$1 AND (o.waktu AT TIME ZONE t.zona)::date BETWEEN $2 AND $3 ORDER BY o.id`
	rows, err := s.DB.Query(ctx, q, tokoID, dari, sampai)
	if err != nil {
		return err
	}
	defer rows.Close()
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil { // BOM UTF-8
		return err
	}
	c := csv.NewWriter(w)
	c.Comma = ';'
	if item {
		_ = c.Write([]string{"No", "Tanggal", "Jam", "Kasir", "Metode", "Status", "Produk", "Qty", "Harga", "Jumlah"})
	} else {
		_ = c.Write([]string{"No", "Tanggal", "Jam", "Kasir", "Metode", "Status", "Subtotal", "Diskon", "Pajak", "Total"})
	}
	for rows.Next() {
		var id, sub, dis, paj, tot int64
		var waktu time.Time
		var kasir, metode, status string
		var nama *string
		var qty *int
		var harga *int64
		if err := rows.Scan(&id, &waktu, &kasir, &metode, &status, &sub, &dis, &paj, &tot, &nama, &qty, &harga); err != nil {
			return err
		}
		wl := waktu.In(loc)
		b := []string{strconv.FormatInt(id, 10), wl.Format("2006-01-02"), wl.Format("15:04"), selCSV(kasir), metode, status}
		if item {
			b = append(b, selCSV(*nama), strconv.Itoa(*qty), strconv.FormatInt(*harga, 10), strconv.FormatInt(int64(*qty)**harga, 10))
		} else {
			b = append(b, strconv.FormatInt(sub, 10), strconv.FormatInt(dis, 10), strconv.FormatInt(paj, 10), strconv.FormatInt(tot, 10))
		}
		if err := c.Write(b); err != nil {
			return err
		}
	}
	c.Flush()
	if err := c.Error(); err != nil {
		return err
	}
	return rows.Err()
}
