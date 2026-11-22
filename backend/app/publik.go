package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Halaman pelanggan (tanpa login): menu toko, pesan dari meja / pesan antar, cek status.

type itemMasuk struct {
	ID    int64  `json:"id"`
	Nama  string `json:"nama"`
	Harga int64  `json:"harga"`
	Qty   int    `json:"qty"`
}

type PesananMasuk struct {
	ID      int64       `json:"id"`
	Kode    string      `json:"kode"`
	Waktu   time.Time   `json:"waktu"`
	Meja    *int        `json:"meja"`
	Nama    string      `json:"nama"`
	HP      string      `json:"hp"`
	Alamat  string      `json:"alamat"`
	Catatan string      `json:"catatan"`
	Items   []itemMasuk `json:"items"`
	Ongkir  int64       `json:"ongkir"`
	Bayar   string      `json:"bayar"`
	Status  string      `json:"status"`
	Total   int64       `json:"total"` // perkiraan: subtotal + pajak + ongkir (angka resmi saat kasir menyelesaikan)
}

const kolomMasuk = `id, kode, waktu, meja, nama, hp, alamat, catatan, items, ongkir, bayar, status`

func scanMasuk(row interface{ Scan(...any) error }, pajak float64) (PesananMasuk, error) {
	var m PesananMasuk
	var items []byte
	if err := row.Scan(&m.ID, &m.Kode, &m.Waktu, &m.Meja, &m.Nama, &m.HP, &m.Alamat, &m.Catatan, &items, &m.Ongkir, &m.Bayar, &m.Status); err != nil {
		return m, err
	}
	if err := json.Unmarshal(items, &m.Items); err != nil {
		return m, err
	}
	var sub int64
	for _, it := range m.Items {
		sub += it.Harga * int64(it.Qty)
	}
	m.Total = sub + int64(math.Round(float64(sub)*pajak/100)) + m.Ongkir
	return m, nil
}

func (s *Server) tokoDariKode(ctx context.Context, kode string) (int64, Toko, error) {
	var id int64
	row := s.DB.QueryRow(ctx, `SELECT id, `+kolomToko+` FROM toko WHERE kode=$1 AND aktif`, strings.ToLower(kode)) // toko dibekukan: menu tidak tampil
	var t Toko
	err := row.Scan(&id, &t.Nama, &t.Kode, &t.Zona, &t.PajakPersen, &t.DiskonMaks, &t.Alamat, &t.Footer, &t.LebarStruk, &t.Rekening, &t.AntarAktif, &t.Ongkir, &t.MejaAktif, &t.QRIS)
	t.AdaQRIS = t.QRIS != ""
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, t, Gagal{"Toko tidak ditemukan"}
	}
	return id, t, err
}

func caraBayar(t Toko) []string {
	b := []string{"tunai"}
	if t.AdaQRIS {
		b = append(b, "qris")
	}
	if t.Rekening != "" {
		b = append(b, "transfer")
	}
	return b
}

func (s *Server) menuPublik(w http.ResponseWriter, r *http.Request) {
	tid, t, err := s.tokoDariKode(r.Context(), r.PathValue("kode"))
	if err != nil {
		tulis(w, 404, map[string]string{"error": "Toko tidak ditemukan"})
		return
	}
	rows, err := s.DB.Query(r.Context(), `SELECT p.id, p.nama, p.harga, p.kategori,
		CASE WHEN f.produk_id IS NULL THEN NULL ELSE '/api/foto/' || p.id || '?v=' || substr(md5(f.data), 1, 8) END
		FROM produk p LEFT JOIN produk_foto f ON f.produk_id=p.id
		WHERE p.toko_id=$1 AND p.aktif AND NOT p.dihapus AND p.stok > 0 ORDER BY lower(p.nama)`, tid)
	if err != nil {
		s.salah(w, err)
		return
	}
	type menu struct {
		ID       int64   `json:"id"`
		Nama     string  `json:"nama"`
		Harga    int64   `json:"harga"`
		Kategori string  `json:"kategori"`
		Gambar   *string `json:"gambar"`
	}
	daftar, err := pgx.CollectRows(rows, pgx.RowToStructByPos[menu]) // stok tidak dibocorkan ke publik
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"toko": map[string]any{"nama": t.Nama, "alamat": t.Alamat, "meja_aktif": t.MejaAktif, "antar_aktif": t.AntarAktif,
		"ongkir": t.Ongkir, "pajak_persen": t.PajakPersen, "bayar": caraBayar(t), "rekening": t.Rekening}, "menu": daftar})
}

const (
	batasPesanIP   = 6  // pesanan per IP per 5 menit
	batasPesanToko = 60 // pesanan per toko per 5 menit: rem spam dari banyak IP
)

func (s *Server) pesanPublik(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tid, t, err := s.tokoDariKode(ctx, r.PathValue("kode"))
	if err != nil {
		tulis(w, 404, map[string]string{"error": "Toko tidak ditemukan"})
		return
	}
	kIP, kT := "p:"+ipKlien(r), "pt:"+t.Kode
	if kunci, err := s.terkunci(ctx, map[string]int{kIP: batasPesanIP, kT: batasPesanToko}); err != nil || kunci {
		if err != nil {
			s.salah(w, err)
		} else {
			tulis(w, 429, map[string]string{"error": "Terlalu banyak pesanan, coba lagi beberapa menit lagi"})
		}
		return
	}
	var d struct {
		Meja    int    `json:"meja"`
		Nama    string `json:"nama"`
		HP      string `json:"hp"`
		Alamat  string `json:"alamat"`
		Catatan string `json:"catatan"`
		Bayar   string `json:"bayar"`
		Items   []struct {
			ID  int64 `json:"id"`
			Qty int   `json:"qty"`
		} `json:"items"`
	}
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	d.Nama, err = cekNama(d.Nama, "Nama", 40)
	d.HP, d.Alamat, d.Catatan = strings.TrimSpace(d.HP), strings.TrimSpace(d.Alamat), strings.TrimSpace(d.Catatan)
	bolehBayar := strings.Join(caraBayar(t), ",")
	switch {
	case err != nil:
	case d.Meja != 0 && (!t.MejaAktif || d.Meja < 1 || d.Meja > 999):
		err = gagal("Pesan dari meja sedang tidak aktif")
	case d.Meja == 0 && !t.AntarAktif:
		err = gagal("Pesan antar sedang tutup")
	case d.Meja == 0 && (len(d.Alamat) < 5 || len(d.HP) < 8):
		err = gagal("Isi nomor HP dan alamat lengkap untuk pesan antar")
	case len(d.HP) > 20 || len(d.Alamat) > 200 || len(d.Catatan) > 200:
		err = gagal("Isian terlalu panjang")
	case !strings.Contains(bolehBayar, d.Bayar) || d.Bayar == "":
		err = gagal("Cara bayar tidak tersedia")
	case len(d.Items) == 0 || len(d.Items) > 50:
		err = gagal("Pilih menu dulu")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	qty := map[int64]int{}
	for _, it := range d.Items {
		if it.Qty < 1 || it.Qty > 99 {
			s.salah(w, gagal("Jumlah tidak valid"))
			return
		}
		qty[it.ID] += it.Qty
	}
	var items []itemMasuk
	for id, n := range qty {
		var it itemMasuk
		var stok int
		err := s.DB.QueryRow(ctx, `SELECT id, nama, harga, stok FROM produk WHERE id=$1 AND toko_id=$2 AND aktif AND NOT dihapus`, id, tid).
			Scan(&it.ID, &it.Nama, &it.Harga, &stok)
		if errors.Is(err, pgx.ErrNoRows) {
			s.salah(w, gagal("Ada menu yang sudah tidak tersedia, muat ulang halaman"))
			return
		}
		if err != nil {
			s.salah(w, err)
			return
		}
		if stok < n {
			s.salah(w, gagal("%s tinggal %d", it.Nama, stok))
			return
		}
		it.Qty = n
		items = append(items, it)
	}
	itemsJSON, _ := json.Marshal(items)
	var meja *int
	ongkir := int64(0)
	if d.Meja != 0 {
		meja = &d.Meja
	} else {
		ongkir = t.Ongkir
	}
	kode := strings.ToLower(acak(9)) // 72 bit acak: status pesanan tidak bisa ditebak orang lain
	kode = strings.NewReplacer("-", "x", "_", "y").Replace(kode)
	if _, err := s.DB.Exec(ctx, `INSERT INTO pesanan_masuk (toko_id, kode, meja, nama, hp, alamat, catatan, items, ongkir, bayar)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, tid, kode, meja, d.Nama, d.HP, d.Alamat, d.Catatan, itemsJSON, ongkir, d.Bayar); err != nil {
		s.salah(w, err)
		return
	}
	if _, err := s.catatGagal(ctx, kIP, kT); err != nil { // hitungan pembatas, bukan gagal
		s.salah(w, err)
		return
	}
	if s.Notif != nil {
		asal := "🛵 Pesan antar"
		if meja != nil {
			asal = fmt.Sprintf("🍽️ Meja %d", *meja)
		}
		s.Notif(tid, fmt.Sprintf("%s: pesanan baru dari %s (%d menu, bayar %s). Buka Dagangni untuk terima.", asal, d.Nama, len(items), strings.ToUpper(d.Bayar)))
	}
	tulis(w, 200, map[string]string{"kode": kode})
}

func (s *Server) ambilMasukPublik(ctx context.Context, kode string) (PesananMasuk, Toko, error) {
	var tid int64
	if err := s.DB.QueryRow(ctx, `SELECT toko_id FROM pesanan_masuk WHERE kode=$1`, kode).Scan(&tid); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PesananMasuk{}, Toko{}, Gagal{"Pesanan tidak ditemukan"}
		}
		return PesananMasuk{}, Toko{}, err
	}
	t, err := s.ambilToko(ctx, tid)
	if err != nil {
		return PesananMasuk{}, t, err
	}
	m, err := scanMasuk(s.DB.QueryRow(ctx, `SELECT `+kolomMasuk+` FROM pesanan_masuk WHERE kode=$1`, kode), t.PajakPersen)
	return m, t, err
}

func (s *Server) statusPublik(w http.ResponseWriter, r *http.Request) {
	m, t, err := s.ambilMasukPublik(r.Context(), r.PathValue("kode"))
	if err != nil {
		tulis(w, 404, map[string]string{"error": "Pesanan tidak ditemukan"})
		return
	}
	m.ID = 0 // id internal tidak perlu diketahui pelanggan
	tulis(w, 200, map[string]any{"pesanan": m, "toko": map[string]any{"nama": t.Nama, "rekening": t.Rekening}})
}

func (s *Server) qrisPublik(w http.ResponseWriter, r *http.Request) {
	m, t, err := s.ambilMasukPublik(r.Context(), r.PathValue("kode"))
	if err != nil || m.Bayar != "qris" || !t.AdaQRIS || m.Status == "batal" || m.Status == "selesai" {
		tulis(w, 404, map[string]string{"error": "QRIS tidak tersedia"})
		return
	}
	isi, err := QRISDinamis(t.QRIS, m.Total)
	if err != nil {
		s.salah(w, err)
		return
	}
	tulisPNG(w, isi)
}

// ---------- sisi kasir ----------

func (s *Server) masukDaftar(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	t, err := s.ambilToko(r.Context(), p.TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	rows, err := s.DB.Query(r.Context(), `SELECT `+kolomMasuk+` FROM pesanan_masuk WHERE toko_id=$1
		AND (status IN ('baru','diproses','diantar') OR waktu > $2) ORDER BY (status IN ('selesai','batal')), id DESC LIMIT 60`,
		p.TokoID, s.Sekarang().Add(-12*time.Hour))
	if err != nil {
		s.salah(w, err)
		return
	}
	defer rows.Close()
	daftar := []PesananMasuk{}
	for rows.Next() {
		m, err := scanMasuk(rows, t.PajakPersen)
		if err != nil {
			s.salah(w, err)
			return
		}
		daftar = append(daftar, m)
	}
	if err := rows.Err(); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"masuk": daftar})
}

var langkahMasuk = map[string][]string{"baru": {"diproses", "batal"}, "diproses": {"diantar", "batal"}, "diantar": {"batal"}}

// masukUbah: baru → diproses (diterima) → diantar; batal kapan saja sebelum selesai. Selesai hanya lewat pembayaran di kasir.
func (s *Server) masukUbah(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct {
		Status string `json:"status"`
	}
	if err == nil {
		err = baca(r, &d)
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var lama string
		if err := tx.QueryRow(ctx, `SELECT status FROM pesanan_masuk WHERE id=$1 AND toko_id=$2 FOR UPDATE`, id, p.TokoID).Scan(&lama); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Pesanan tidak ada")
			}
			return err
		}
		ok := false
		for _, x := range langkahMasuk[lama] {
			ok = ok || x == d.Status
		}
		if !ok {
			return gagal("Status pesanan sudah berubah, muat ulang")
		}
		if _, err := tx.Exec(ctx, `UPDATE pesanan_masuk SET status=$2 WHERE id=$1`, id, d.Status); err != nil {
			return err
		}
		return audit(ctx, tx, p, "pesanan pelanggan", fmt.Sprintf("#%d %s → %s", id, lama, d.Status))
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

// ---------- foto produk ----------

func (s *Server) fotoSimpan(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct {
		Gambar string `json:"gambar"`
		Hapus  bool   `json:"hapus"`
	}
	if err == nil {
		err = baca(r, &d)
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	var ada bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM produk WHERE id=$1 AND toko_id=$2 AND NOT dihapus)`, id, p.TokoID).Scan(&ada); err != nil || !ada {
		s.salah(w, errorAtau(err, gagal("Produk tidak ada")))
		return
	}
	if d.Hapus {
		_, err = s.DB.Exec(ctx, `DELETE FROM produk_foto WHERE produk_id=$1`, id)
	} else {
		if i := strings.Index(d.Gambar, ","); strings.HasPrefix(d.Gambar, "data:") && i > 0 {
			d.Gambar = d.Gambar[i+1:]
		}
		b, e := base64.StdEncoding.DecodeString(d.Gambar)
		tipe := http.DetectContentType(b)
		_, _, eImg := image.DecodeConfig(bytes.NewReader(b)) // isi benar-benar gambar, bukan hanya berlabel gambar
		switch {
		case e != nil || eImg != nil || (tipe != "image/jpeg" && tipe != "image/png" && tipe != "image/webp"):
			err = gagal("Foto harus JPG, PNG, atau WEBP")
		case len(b) > 600<<10:
			err = gagal("Foto terlalu besar")
		default:
			_, err = s.DB.Exec(ctx, `INSERT INTO produk_foto (produk_id, tipe, data) VALUES ($1,$2,$3)
				ON CONFLICT (produk_id) DO UPDATE SET tipe=excluded.tipe, data=excluded.data`, id, tipe, b)
		}
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

func errorAtau(err, lain error) error {
	if err != nil {
		return err
	}
	return lain
}

// foto: publik (tampil di menu pelanggan). URL memuat ?v=hash, jadi aman di-cache lama.
func (s *Server) foto(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var tipe string
	var b []byte
	if err := s.DB.QueryRow(r.Context(), `SELECT tipe, data FROM produk_foto WHERE produk_id=$1`, id).Scan(&tipe, &b); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", tipe)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	_, _ = w.Write(b)
}

// mejaQR: QR berisi link menu toko untuk meja N (0 = link pesan antar), untuk dicetak pemilik.
func (s *Server) mejaQR(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("meja"))
	if n < 0 || n > 999 {
		s.salah(w, gagal("Nomor meja 1-999"))
		return
	}
	skema := "http"
	if s.CookieSecure || r.Header.Get("X-Forwarded-Proto") == "https" {
		skema = "https"
	}
	url := fmt.Sprintf("%s://%s/pesan/%s", skema, r.Host, penggunaDari(r).KodeToko)
	if n > 0 {
		url += "?meja=" + strconv.Itoa(n)
	}
	tulisPNG(w, url)
}
