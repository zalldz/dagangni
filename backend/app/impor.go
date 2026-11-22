package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// Impor data laporin (hasil alat/ekspor_laporin.py) menjadi satu toko baru. Satu transaksi: gagal = tidak ada yang tersimpan.

type dataLaporin struct {
	Setting map[string]string `json:"setting"`
	Kasir   []struct {
		Nama  string `json:"nama"`
		Hash  string `json:"pin_hash"`
		Role  string `json:"role"`
		Aktif int    `json:"aktif"`
	} `json:"kasir"`
	Produk []struct {
		ID       int64   `json:"id"`
		Nama     string  `json:"nama"`
		Harga    int64   `json:"harga"`
		Stok     int     `json:"stok"`
		Aktif    int     `json:"aktif"`
		Kategori string  `json:"kategori"`
		Foto     *string `json:"foto"`
	} `json:"produk"`
	Orders []struct {
		ID       int64   `json:"id"`
		TS       string  `json:"ts"`
		Kasir    string  `json:"kasir"`
		Subtotal int64   `json:"subtotal"`
		Diskon   *int64  `json:"diskon"`
		Pajak    *int64  `json:"pajak"`
		Total    int64   `json:"total"`
		Metode   string  `json:"metode"`
		Bayar    *int64  `json:"bayar"`
		Kembali  *int64  `json:"kembali"`
		Status   string  `json:"status"`
		ShiftID  *int64  `json:"shift_id"`
		Kunci    *string `json:"kunci"`
		Ongkir   *int64  `json:"ongkir"`
		Offline  *int    `json:"offline"`
	} `json:"orders"`
	Item []struct {
		OrderID  int64  `json:"order_id"`
		ProdukID int64  `json:"produk_id"`
		Nama     string `json:"nama"`
		Harga    int64  `json:"harga"`
		Qty      int    `json:"qty"`
	} `json:"order_item"`
	Shift []struct {
		ID        int64   `json:"id"`
		Kasir     string  `json:"kasir"`
		Buka      string  `json:"buka_ts"`
		Modal     int64   `json:"modal"`
		Tutup     *string `json:"tutup_ts"`
		KasHitung *int64  `json:"kas_hitung"`
		KasSistem *int64  `json:"kas_sistem"`
	} `json:"shift"`
	Transaksi []struct {
		TS        string `json:"ts"`
		Jenis     string `json:"jenis"`
		Deskripsi string `json:"deskripsi"`
		Jumlah    int64  `json:"jumlah"`
	} `json:"transaksi"`
	Pesanan []struct {
		Kode    string  `json:"kode"`
		TS      string  `json:"ts"`
		Nama    string  `json:"nama"`
		HP      *string `json:"hp"`
		Alamat  *string `json:"alamat"`
		Catatan *string `json:"catatan"`
		Items   string  `json:"items"`
		Ongkir  *int64  `json:"ongkir"`
		Status  string  `json:"status"`
		OrderID *int64  `json:"order_id"`
		Bayar   *string `json:"bayar"`
	} `json:"pesanan"`
	Audit []struct {
		TS     string `json:"ts"`
		User   string `json:"user"`
		Aksi   string `json:"aksi"`
		Detail string `json:"detail"`
	} `json:"audit"`
}

func nol[T any](p *T) T {
	var z T
	if p == nil {
		return z
	}
	return *p
}

func ImporLaporin(ctx context.Context, db *pgxpool.Pool, isi []byte, kode string) (string, error) {
	var d dataLaporin
	if err := json.Unmarshal(isi, &d); err != nil {
		return "", fmt.Errorf("file bukan ekspor laporin: %w", err)
	}
	kode = strings.ToLower(strings.TrimSpace(kode))
	if kode == "" || reBukanHuruf.ReplaceAllString(kode, "") == "" || strings.Trim(reBukanHuruf.ReplaceAllString(kode, "-"), "-") != kode {
		return "", fmt.Errorf("kode toko hanya huruf kecil, angka, dan tanda minus")
	}
	loc, _ := time.LoadLocation("Asia/Jakarta") // laporin mencatat jam lokal WIB tanpa zona
	waktu := func(s string) (time.Time, error) {
		if len(s) > 19 {
			s = s[:19]
		}
		return time.ParseInLocation("2006-01-02 15:04:05", s, loc)
	}
	st := d.Setting
	angkaSet := func(k string, def int64) int64 {
		if v, err := strconv.ParseInt(st[k], 10, 64); err == nil {
			return v
		}
		return def
	}
	desimal := func(k string, def float64) float64 {
		if v, err := strconv.ParseFloat(st[k], 64); err == nil {
			return v
		}
		return def
	}
	lebar := int64(32)
	if angkaSet("lebar", 32) >= 48 {
		lebar = 48
	}
	qris := strings.TrimSpace(st["qris_statis"])
	if qris != "" && cekQRIS(qris) != nil {
		qris = ""
	}
	nama := strings.TrimSpace(st["toko"])
	if nama == "" {
		nama = "Toko Saya"
	}
	var ringkas []string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var tid int64
		if err := tx.QueryRow(ctx, `INSERT INTO toko (kode, nama, pajak_persen, diskon_maks, alamat, footer, lebar_struk, qris_statis, rekening, antar_aktif, ongkir, meja_aktif)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true) RETURNING id`,
			kode, nama, desimal("pajak", 0), desimal("diskon_maks", 10), st["alamat"], firstNonEmpty(st["footer"], "Terima kasih!"), lebar, qris,
			st["rekening"], st["antar"] == "1", angkaSet("ongkir", 0)).Scan(&tid); err != nil {
			return fmt.Errorf("toko (kode %q sudah dipakai?): %w", kode, err)
		}
		// pengguna: hash PIN laporin dipertahankan (cocokPin), jadi semua orang masuk dengan PIN yang sama
		pengguna := map[string]int64{}
		for _, k := range d.Kasir {
			peran := "kasir"
			if k.Role == "owner" {
				peran = "owner"
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO pengguna (toko_id, nama, pin_hash, peran, aktif) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
				tid, k.Nama, k.Hash, peran, k.Aktif == 1).Scan(&id); err != nil {
				return fmt.Errorf("kasir %s: %w", k.Nama, err)
			}
			pengguna[strings.ToLower(k.Nama)] = id
		}
		idPengguna := func(nama string) (int64, error) { // nama di riwayat yang akunnya sudah tidak ada: dibuat nonaktif
			if id, ok := pengguna[strings.ToLower(nama)]; ok {
				return id, nil
			}
			h, _ := bcrypt.GenerateFromPassword([]byte(acak(16)), bcrypt.DefaultCost)
			var id int64
			err := tx.QueryRow(ctx, `INSERT INTO pengguna (toko_id, nama, pin_hash, peran, aktif) VALUES ($1,$2,$3,'kasir',false) RETURNING id`, tid, nama, string(h)).Scan(&id)
			pengguna[strings.ToLower(nama)] = id
			return id, err
		}
		produk := map[int64]int64{}
		foto := 0
		for _, p := range d.Produk {
			kat := p.Kategori
			if kat != "Minuman" {
				kat = "Makanan"
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO produk (toko_id, nama, harga, stok, kategori, aktif) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
				tid, p.Nama, max(p.Harga, 1), max(p.Stok, 0), kat, p.Aktif == 1).Scan(&id); err != nil {
				return fmt.Errorf("produk %s: %w", p.Nama, err)
			}
			produk[p.ID] = id
			if p.Foto != nil {
				if b, err := base64.StdEncoding.DecodeString(*p.Foto); err == nil {
					if _, err := tx.Exec(ctx, `INSERT INTO produk_foto (produk_id, tipe, data) VALUES ($1,$2,$3)`, id, httpTipe(b), b); err != nil {
						return err
					}
					foto++
				}
			}
		}
		idProduk := func(lama int64, nama string, harga int64) (int64, error) { // produk yang sudah dihapus di laporin: riwayat tetap utuh
			if id, ok := produk[lama]; ok {
				return id, nil
			}
			var id int64
			err := tx.QueryRow(ctx, `INSERT INTO produk (toko_id, nama, harga, stok, aktif, dihapus) VALUES ($1,$2,$3,0,false,true) RETURNING id`, tid, nama, max(harga, 1)).Scan(&id)
			produk[lama] = id
			return id, err
		}
		shift := map[int64]int64{}
		for _, x := range d.Shift {
			uid, err := idPengguna(x.Kasir)
			if err != nil {
				return err
			}
			buka, err := waktu(x.Buka)
			if err != nil {
				return fmt.Errorf("shift %d: %w", x.ID, err)
			}
			var tutup *time.Time
			if x.Tutup != nil {
				t, err := waktu(*x.Tutup)
				if err != nil {
					return err
				}
				tutup = &t
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO shift (toko_id, pengguna_id, buka, modal, tutup, kas_hitung, kas_sistem) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
				tid, uid, buka, x.Modal, tutup, x.KasHitung, x.KasSistem).Scan(&id); err != nil {
				return err
			}
			shift[x.ID] = id
		}
		order := map[int64]int64{}
		for _, o := range d.Orders {
			uid, err := idPengguna(o.Kasir)
			if err != nil {
				return err
			}
			w, err := waktu(o.TS)
			if err != nil {
				return fmt.Errorf("order %d: %w", o.ID, err)
			}
			var sh *int64
			if v, ok := shift[nol(o.ShiftID)]; ok {
				sh = &v
			}
			metode := o.Metode
			if metode != "qris" && metode != "transfer" {
				metode = "tunai"
			}
			status := "selesai"
			if o.Status == "batal" {
				status = "batal"
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO pesanan (toko_id, pengguna_id, shift_id, waktu, subtotal, diskon, pajak, total, metode, bayar, kembali, status, kunci, offline, ongkir)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`,
				tid, uid, sh, w, o.Subtotal, nol(o.Diskon), nol(o.Pajak), o.Total, metode, max(nol(o.Bayar), o.Total), max(nol(o.Kembali), 0), status, o.Kunci, nol(o.Offline) == 1, nol(o.Ongkir)).Scan(&id); err != nil {
				return fmt.Errorf("order %d: %w", o.ID, err)
			}
			order[o.ID] = id
		}
		for _, it := range d.Item {
			oid, ok := order[it.OrderID]
			if !ok || it.Qty < 1 {
				continue
			}
			pid, err := idProduk(it.ProdukID, it.Nama, it.Harga)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO pesanan_item (pesanan_id, produk_id, nama, harga, qty) VALUES ($1,$2,$3,$4,$5)`, oid, pid, it.Nama, it.Harga, it.Qty); err != nil {
				return err
			}
		}
		kas := 0
		for _, k := range d.Transaksi {
			if k.Jumlah <= 0 || (k.Jenis != "masuk" && k.Jenis != "keluar") {
				continue
			}
			w, err := waktu(k.TS)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO kas (toko_id, waktu, jenis, keterangan, jumlah) VALUES ($1,$2,$3,$4,$5)`,
				tid, w, k.Jenis, firstNonEmpty(k.Deskripsi, k.Jenis), k.Jumlah); err != nil {
				return err
			}
			kas++
		}
		masuk := 0
		for _, p := range d.Pesanan {
			var lama []struct {
				ID  int64 `json:"id"`
				Qty int   `json:"qty"`
			}
			if err := json.Unmarshal([]byte(p.Items), &lama); err != nil {
				continue
			}
			var items []itemMasuk
			for _, x := range lama {
				var it itemMasuk
				pid, err := idProduk(x.ID, "Produk lama", 1)
				if err != nil {
					return err
				}
				_ = tx.QueryRow(ctx, `SELECT nama, harga FROM produk WHERE id=$1`, pid).Scan(&it.Nama, &it.Harga)
				it.ID, it.Qty = pid, x.Qty
				items = append(items, it)
			}
			ij, _ := json.Marshal(items)
			w, err := waktu(p.TS)
			if err != nil {
				return err
			}
			var oid *int64
			if v, ok := order[nol(p.OrderID)]; ok {
				oid = &v
			}
			bayar := nol(p.Bayar)
			if bayar != "qris" && bayar != "transfer" {
				bayar = "tunai"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO pesanan_masuk (toko_id, kode, waktu, nama, hp, alamat, catatan, items, ongkir, bayar, status, pesanan_id)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
				tid, kode+"-"+strings.ToLower(p.Kode), w, p.Nama, nol(p.HP), nol(p.Alamat), nol(p.Catatan), ij, nol(p.Ongkir), bayar, p.Status, oid); err != nil {
				return fmt.Errorf("pesanan antar %s: %w", p.Kode, err)
			}
			masuk++
		}
		for _, a := range d.Audit {
			w, err := waktu(a.TS)
			if err != nil {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO audit (toko_id, waktu, pengguna, aksi, detail) VALUES ($1,$2,$3,$4,$5)`, tid, w, a.User, a.Aksi, a.Detail); err != nil {
				return err
			}
		}
		ringkas = []string{
			fmt.Sprintf("toko %q kode %s", nama, kode), fmt.Sprintf("%d pengguna", len(d.Kasir)), fmt.Sprintf("%d produk (%d foto)", len(d.Produk), foto),
			fmt.Sprintf("%d transaksi", len(order)), fmt.Sprintf("%d shift", len(shift)), fmt.Sprintf("%d catatan uang", kas),
			fmt.Sprintf("%d pesanan antar", masuk), fmt.Sprintf("%d audit", len(d.Audit)),
		}
		return audit(ctx, tx, Pengguna{TokoID: tid, Nama: "sistem"}, "impor", "dipindahkan dari laporin: "+strings.Join(ringkas, ", "))
	})
	return strings.Join(ringkas, ", "), err
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func httpTipe(b []byte) string {
	if len(b) > 3 && b[0] == 0x89 && b[1] == 'P' {
		return "image/png"
	}
	if len(b) > 12 && string(b[8:12]) == "WEBP" {
		return "image/webp"
	}
	return "image/jpeg"
}
