package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Item struct {
	ProdukID int64  `json:"produk_id"`
	Nama     string `json:"nama"`
	Harga    int64  `json:"harga"`
	Qty      int    `json:"qty"`
}

type Pesanan struct {
	ID       int64     `json:"id"`
	Waktu    time.Time `json:"waktu"`
	Kasir    string    `json:"kasir"`
	Subtotal int64     `json:"subtotal"`
	Diskon   int64     `json:"diskon"`
	Pajak    int64     `json:"pajak"`
	Total    int64     `json:"total"`
	Metode   string    `json:"metode"`
	Bayar    int64     `json:"bayar"`
	Kembali  int64     `json:"kembali"`
	Ongkir   int64     `json:"ongkir"`
	Status   string    `json:"status"`
	Offline  bool      `json:"offline"`
	// nama pemilik yang menyetujui diskon kasir di atas batas
	Disetujui *string `json:"disetujui"`
	Items     []Item  `json:"items"`
}

type inputPesanan struct {
	Items []struct {
		ID  int64 `json:"id"`
		Qty int   `json:"qty"`
	} `json:"items"`
	DiskonTipe  string     `json:"diskon_tipe"` // "persen" | "nominal" | ""
	DiskonNilai float64    `json:"diskon_nilai"`
	Metode      string     `json:"metode"`
	Bayar       int64      `json:"bayar"`
	Kunci       string     `json:"kunci"`
	Waktu       *time.Time `json:"waktu"`       // diisi HP untuk transaksi yang dibuat saat offline
	PinPemilik  string     `json:"pin_pemilik"` // persetujuan diskon kasir di atas batas
	MasukID     int64      `json:"masuk_id"`    // pesanan pelanggan (meja/antar) yang diselesaikan di kasir
}

// hitungDiskon: hasil dibulatkan ke rupiah, tidak pernah melebihi subtotal.
func hitungDiskon(subtotal int64, tipe string, nilai float64) (diskon int64, persen float64, err error) {
	switch tipe {
	case "", "persen":
		if nilai < 0 || nilai > 100 {
			return 0, 0, gagal("Diskon persen 0-100")
		}
		return int64(math.Round(float64(subtotal) * nilai / 100)), nilai, nil
	case "nominal":
		if nilai < 0 || nilai > float64(subtotal) {
			return 0, 0, gagal("Diskon tidak boleh lebih dari subtotal")
		}
		if subtotal == 0 {
			return 0, 0, nil
		}
		return int64(nilai), nilai / float64(subtotal) * 100, nil
	}
	return 0, 0, gagal("Jenis diskon tidak valid")
}

func (s *Server) pesananBuat(w http.ResponseWriter, r *http.Request) {
	var d inputPesanan
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	setuju := ""
	if d.PinPemilik != "" && p.Peran != "owner" {
		var err error
		if setuju, err = s.cekPinPemilik(r, p, d.PinPemilik); err != nil {
			s.salah(w, err)
			return
		}
	}
	id, err := s.buatPesanan(r.Context(), p, d, setuju)
	if err != nil {
		s.salah(w, err)
		return
	}
	o, err := s.ambilPesanan(r.Context(), penggunaDari(r).TokoID, id)
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, o)
}

// buatPesanan: setuju = nama pemilik yang sudah memverifikasi PIN untuk diskon di atas batas ("" = tidak ada).
func (s *Server) buatPesanan(ctx context.Context, p Pengguna, d inputPesanan, setuju string) (int64, error) {
	switch {
	case d.Metode != "tunai" && d.Metode != "qris" && d.Metode != "transfer":
		return 0, gagal("Metode bayar tidak valid")
	case d.Kunci != "" && (len(d.Kunci) < 8 || len(d.Kunci) > 64):
		return 0, gagal("Kunci transaksi tidak valid")
	case len(d.Items) == 0 || len(d.Items) > 200:
		return 0, gagal("Keranjang kosong")
	}
	qty := map[int64]int{} // produk yang sama dua kali di keranjang digabung
	for _, it := range d.Items {
		if it.Qty < 1 || it.Qty > 10_000 {
			return 0, gagal("Jumlah barang tidak valid")
		}
		qty[it.ID] += it.Qty
	}
	ids := make([]int64, 0, len(qty))
	for id := range qty {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] }) // urutan kunci baris tetap: tidak saling tunggu (deadlock)

	var pesananID int64
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if d.Kunci != "" { // kiriman ulang dari HP (sinkron offline): kembalikan pesanan yang sudah ada
			err := tx.QueryRow(ctx, `SELECT id FROM pesanan WHERE toko_id=$1 AND kunci=$2`, p.TokoID, d.Kunci).Scan(&pesananID)
			if err == nil || !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		var pajakPersen, diskonMaks float64
		var shiftID *int64
		var bukaShift *time.Time
		if err := tx.QueryRow(ctx, `SELECT t.pajak_persen::float8, t.diskon_maks::float8, s.id, s.buka FROM toko t
			LEFT JOIN shift s ON s.pengguna_id=$2 AND s.tutup IS NULL WHERE t.id=$1`, p.TokoID, p.ID).
			Scan(&pajakPersen, &diskonMaks, &shiftID, &bukaShift); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nama, harga, stok FROM produk
			WHERE toko_id=$1 AND id = ANY($2) AND aktif AND NOT dihapus ORDER BY id FOR UPDATE`, p.TokoID, ids)
		if err != nil {
			return err
		}
		var items []Item
		var subtotal int64
		for rows.Next() {
			var it Item
			var stok int
			if err := rows.Scan(&it.ProdukID, &it.Nama, &it.Harga, &stok); err != nil {
				rows.Close()
				return err
			}
			it.Qty = qty[it.ProdukID]
			if stok < it.Qty {
				rows.Close()
				return gagal("Stok %s tinggal %d", it.Nama, stok)
			}
			subtotal += it.Harga * int64(it.Qty)
			items = append(items, it)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(items) != len(ids) {
			return gagal("Ada produk yang sudah tidak dijual, muat ulang daftar produk")
		}
		diskon, persen, err := hitungDiskon(subtotal, d.DiskonTipe, d.DiskonNilai)
		if err != nil {
			return err
		}
		var disetujui *string
		if p.Peran != "owner" && persen > diskonMaks+1e-9 {
			if setuju == "" {
				return gagal("Diskon di atas %g%% perlu PIN pemilik", diskonMaks)
			}
			disetujui = &setuju
		}
		pajak := int64(math.Round(float64(subtotal-diskon) * pajakPersen / 100))
		var ongkir int64
		if d.MasukID != 0 {
			var st string
			if err := tx.QueryRow(ctx, `SELECT ongkir, status FROM pesanan_masuk WHERE id=$1 AND toko_id=$2 FOR UPDATE`, d.MasukID, p.TokoID).Scan(&ongkir, &st); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return gagal("Pesanan pelanggan tidak ada")
				}
				return err
			}
			if st != "diproses" && st != "diantar" {
				return gagal("Pesanan pelanggan sudah %s", st)
			}
		}
		total := subtotal - diskon + pajak + ongkir
		bayar := total
		if d.Metode == "tunai" {
			if d.Bayar < total || d.Bayar > maksUang {
				return gagal("Uang diterima kurang dari total")
			}
			bayar = d.Bayar
		}
		waktu := s.Sekarang()
		if d.Waktu != nil { // offline: percaya jam HP, tapi tidak boleh di masa depan / mundur sebelum shift dibuka atau lewat 24 jam
			waktu = *d.Waktu
			batas := s.Sekarang().Add(-24 * time.Hour)
			if bukaShift != nil && bukaShift.After(batas) {
				batas = *bukaShift
			}
			if waktu.Before(batas) {
				waktu = batas
			}
			if waktu.After(s.Sekarang()) {
				waktu = s.Sekarang()
			}
		}
		var kunci *string
		if d.Kunci != "" {
			kunci = &d.Kunci
		}
		if err := tx.QueryRow(ctx, `INSERT INTO pesanan (toko_id, pengguna_id, shift_id, waktu, subtotal, diskon, pajak, total, metode, bayar, kembali, kunci, offline, disetujui, ongkir)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`,
			p.TokoID, p.ID, shiftID, waktu, subtotal, diskon, pajak, total, d.Metode, bayar, bayar-total, kunci, d.Waktu != nil, disetujui, ongkir).Scan(&pesananID); err != nil {
			return err
		}
		if d.MasukID != 0 {
			if _, err := tx.Exec(ctx, `UPDATE pesanan_masuk SET status='selesai', pesanan_id=$2 WHERE id=$1`, d.MasukID, pesananID); err != nil {
				return err
			}
		}
		if disetujui != nil {
			if err := audit(ctx, tx, p, "diskon", fmt.Sprintf("pesanan #%d diskon Rp%d (%.0f%%) disetujui %s", pesananID, diskon, persen, setuju)); err != nil {
				return err
			}
		}
		for _, it := range items {
			if _, err := tx.Exec(ctx, `INSERT INTO pesanan_item (pesanan_id, produk_id, nama, harga, qty) VALUES ($1,$2,$3,$4,$5)`,
				pesananID, it.ProdukID, it.Nama, it.Harga, it.Qty); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE produk SET stok = stok - $2 WHERE id=$1`, it.ProdukID, it.Qty); err != nil {
				return err
			}
		}
		return nil
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && d.Kunci != "" { // kiriman ulang bersamaan: yang kalah ambil hasil yang menang
		err = s.DB.QueryRow(ctx, `SELECT id FROM pesanan WHERE toko_id=$1 AND kunci=$2`, p.TokoID, d.Kunci).Scan(&pesananID)
	}
	return pesananID, err
}

func (s *Server) ambilPesanan(ctx context.Context, tokoID, id int64) (*Pesanan, error) {
	var o Pesanan
	err := s.DB.QueryRow(ctx, `SELECT o.id, o.waktu, u.nama, o.subtotal, o.diskon, o.pajak, o.total, o.metode, o.bayar, o.kembali, o.status, o.offline, o.disetujui, o.ongkir
		FROM pesanan o JOIN pengguna u ON u.id=o.pengguna_id WHERE o.id=$1 AND o.toko_id=$2`, id, tokoID).
		Scan(&o.ID, &o.Waktu, &o.Kasir, &o.Subtotal, &o.Diskon, &o.Pajak, &o.Total, &o.Metode, &o.Bayar, &o.Kembali, &o.Status, &o.Offline, &o.Disetujui, &o.Ongkir)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, gagal("Pesanan tidak ada")
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT produk_id, nama, harga, qty FROM pesanan_item WHERE pesanan_id=$1 ORDER BY nama`, id)
	if err != nil {
		return nil, err
	}
	o.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
	return &o, err
}

// pesananDaftar: transaksi hari ini (zona toko). Kasir hanya melihat miliknya.
func (s *Server) pesananDaftar(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	var tgl *string // ?tanggal=YYYY-MM-DD; kosong = hari ini
	if v := r.URL.Query().Get("tanggal"); v != "" {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			s.salah(w, gagal("tanggal tidak valid"))
			return
		}
		tgl = &v
	}
	rows, err := s.DB.Query(r.Context(), `SELECT o.id, o.waktu, u.nama, o.subtotal, o.diskon, o.pajak, o.total, o.metode, o.bayar, o.kembali, o.status, o.offline, o.disetujui, o.ongkir
		FROM pesanan o JOIN pengguna u ON u.id=o.pengguna_id JOIN toko t ON t.id=o.toko_id
		WHERE o.toko_id=$1 AND (o.waktu AT TIME ZONE t.zona)::date = COALESCE($5::date, ($2::timestamptz AT TIME ZONE t.zona)::date)
		  AND ($3 OR o.pengguna_id=$4) ORDER BY o.id DESC`, p.TokoID, s.Sekarang(), p.Peran == "owner", p.ID, tgl)
	if err != nil {
		s.salah(w, err)
		return
	}
	daftar, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Pesanan, error) {
		var o Pesanan
		err := row.Scan(&o.ID, &o.Waktu, &o.Kasir, &o.Subtotal, &o.Diskon, &o.Pajak, &o.Total, &o.Metode, &o.Bayar, &o.Kembali, &o.Status, &o.Offline, &o.Disetujui, &o.Ongkir)
		return o, err
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"pesanan": daftar})
}

// pesananBatal: stok dikembalikan, tercatat di audit.
func (s *Server) pesananBatal(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var total int64
		var shiftID *int64
		if err := tx.QueryRow(ctx, `UPDATE pesanan SET status='batal' WHERE id=$1 AND toko_id=$2 AND status='selesai' RETURNING total, shift_id`,
			id, p.TokoID).Scan(&total, &shiftID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Pesanan tidak ada atau sudah dibatalkan")
			}
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE produk SET stok = stok + i.qty FROM pesanan_item i WHERE i.pesanan_id=$1 AND produk.id=i.produk_id`, id); err != nil {
			return err
		}
		if err := sinkronShift(ctx, tx, shiftID); err != nil {
			return err
		}
		return audit(ctx, tx, p, "batal pesanan", fmt.Sprintf("#%d Rp%d", id, total))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

// pesananMetode (pemilik): koreksi metode bayar bila kasir salah pilih. Laci shift dihitung ulang.
func (s *Server) pesananMetode(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct {
		Metode string `json:"metode"`
	}
	if err == nil {
		err = baca(r, &d)
	}
	if err == nil && d.Metode != "tunai" && d.Metode != "qris" && d.Metode != "transfer" {
		err = gagal("Metode bayar tidak valid")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var lama string
		var shiftID *int64
		if err := tx.QueryRow(ctx, `SELECT metode, shift_id FROM pesanan WHERE id=$1 AND toko_id=$2 AND status='selesai' FOR UPDATE`, id, p.TokoID).
			Scan(&lama, &shiftID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Pesanan tidak ada atau sudah dibatalkan")
			}
			return err
		}
		// uang diterima dianggap pas: kembalian lama tidak berlaku untuk metode baru
		if _, err := tx.Exec(ctx, `UPDATE pesanan SET metode=$2, bayar=total, kembali=0 WHERE id=$1`, id, d.Metode); err != nil {
			return err
		}
		if err := sinkronShift(ctx, tx, shiftID); err != nil {
			return err
		}
		return audit(ctx, tx, p, "koreksi", fmt.Sprintf("pesanan #%d metode %s → %s", id, lama, d.Metode))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}
