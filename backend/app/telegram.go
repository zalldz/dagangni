package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// Satu bot untuk semua toko. Pemilik menghubungkan chat-nya lewat kode sekali pakai dari aplikasi.
type Telegram struct {
	Token    string
	API      string // https://api.telegram.org (diganti di tes)
	S        *Server
	Client   *http.Client
	Username string
}

func BaruTelegram(token string, s *Server) *Telegram {
	return &Telegram{Token: token, API: "https://api.telegram.org", S: s, Client: &http.Client{Timeout: 70 * time.Second}}
}

// panggil API Telegram. Galat tidak pernah memuat URL (berisi token).
func (t *Telegram) panggil(ctx context.Context, metode string, body any, hasil any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", t.API+"/bot"+t.Token+"/"+metode, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("telegram %s: permintaan tidak valid", metode)
	}
	req.Header.Set("Content-Type", "application/json")
	return t.kirimReq(req, metode, hasil)
}

func (t *Telegram) kirimReq(req *http.Request, metode string, hasil any) error {
	res, err := t.Client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("telegram %s: %v", metode, err)
	}
	defer res.Body.Close()
	var r struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil || !r.OK {
		return fmt.Errorf("telegram %s: %s (HTTP %d)", metode, r.Description, res.StatusCode)
	}
	if hasil != nil {
		return json.Unmarshal(r.Result, hasil)
	}
	return nil
}

var tombol = map[string]any{"keyboard": [][]map[string]string{
	{{"text": "📊 Rekap hari ini"}, {"text": "📈 Rekap minggu"}},
	{{"text": "📦 Produk"}, {"text": "❓ Bantuan"}},
}, "resize_keyboard": true, "is_persistent": true}

func (t *Telegram) Kirim(ctx context.Context, chatID int64, teks string) error {
	return t.panggil(ctx, "sendMessage", map[string]any{"chat_id": chatID, "text": teks, "reply_markup": tombol}, nil)
}

func (t *Telegram) kirimFile(ctx context.Context, chatID int64, nama string, isi []byte, keterangan string) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	_ = mw.WriteField("caption", keterangan)
	fw, _ := mw.CreateFormFile("document", nama)
	_, _ = fw.Write(isi)
	_ = mw.Close()
	req, err := http.NewRequestWithContext(ctx, "POST", t.API+"/bot"+t.Token+"/sendDocument", &buf)
	if err != nil {
		return errors.New("telegram sendDocument: permintaan tidak valid")
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return t.kirimReq(req, "sendDocument", nil)
}

// KabariToko: kirim ke pemilik toko di latar belakang; gagal kirim tidak boleh menggagalkan transaksi.
func (t *Telegram) KabariToko(tokoID int64, teks string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var chat int64
		if err := t.S.DB.QueryRow(ctx, `SELECT chat_id FROM telegram_chat WHERE toko_id=$1`, tokoID).Scan(&chat); err != nil {
			return // toko belum menghubungkan Telegram
		}
		if err := t.Kirim(ctx, chat, teks); err != nil {
			slog.Warn("kabar telegram gagal", "toko", tokoID, "err", err)
		}
	}()
}

// Jalan: ambil pesan masuk (long polling) dan jalankan jadwal laporan sampai ctx selesai.
func (t *Telegram) Jalan(ctx context.Context) {
	var me struct {
		Username string `json:"username"`
	}
	if err := t.panggil(ctx, "getMe", map[string]any{}, &me); err != nil {
		slog.Error("bot telegram tidak aktif", "err", err)
		return
	}
	t.Username = me.Username
	slog.Info("bot telegram jalan", "bot", "@"+me.Username)
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			t.Jadwal(ctx, t.S.Sekarang())
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	offset := 0
	for ctx.Err() == nil {
		var upd []struct {
			ID      int    `json:"update_id"`
			Message *pesan `json:"message"`
		}
		if err := t.panggil(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 50, "allowed_updates": []string{"message"}}, &upd); err != nil {
			if ctx.Err() == nil {
				slog.Warn("ambil pesan telegram", "err", err)
				time.Sleep(5 * time.Second)
			}
			continue
		}
		for _, u := range upd {
			offset = u.ID + 1
			if u.Message != nil && u.Message.Chat.Type == "private" {
				t.Tangani(ctx, *u.Message)
			}
		}
	}
}

type pesan struct {
	ID   int    `json:"message_id"`
	Text string `json:"text"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
}

const bantuan = `Dagangni di Telegram 👋

• 📊 Rekap hari ini / 📈 Rekap minggu
• 📦 Produk → daftar harga & stok
• produk kopi 15000 50 → tambah/ubah produk (harga, stok)
• stok kopi +20 → tambah stok (stok kopi 20 = jadi 20)
• beli gula 50rb → catat uang keluar
• terima titipan 100rb → catat uang masuk
• /pin 123456 → ganti PIN pemilik kalau lupa
• /kasir → alamat & kode toko

Otomatis: rekap tiap malam 20.00, rekap mingguan Senin 07.00 (+ file Excel), peringatan stok menipis 08.00, kabar pesanan pelanggan & keamanan.`

var (
	reProduk   = regexp.MustCompile(`(?i)^produk\s+(.+?)\s+(\d[\d.]*)\s+(\d+)$`)
	reStok     = regexp.MustCompile(`(?i)^stok\s+(.+?)\s+([+-]?\d+)$`)
	reCatat    = regexp.MustCompile(`(?i)^\s*(\w+)\s+(.*?)\s*(-?\d[\d.,]*)\s*(k|rb|ribu|jt|juta)?\s*$`)
	kataMasuk  = map[string]bool{"jual": true, "masuk": true, "terima": true, "dapat": true}
	kataKeluar = map[string]bool{"beli": true, "bayar": true, "keluar": true, "catat": true, "belanja": true}
	kali       = map[string]float64{"k": 1e3, "rb": 1e3, "ribu": 1e3, "jt": 1e6, "juta": 1e6}
)

// parseCatat: "beli gula 50rb" → keluar, gula, 50000 (format sama dengan laporin).
func parseCatat(teks string) (jenis, ket string, jumlah int64, ok bool) {
	m := reCatat.FindStringSubmatch(teks)
	if m == nil {
		return
	}
	if strings.HasPrefix(m[3], "-") { // jumlah minus ditolak, bukan dianggap bagian keterangan
		return
	}
	kata := strings.ToLower(m[1])
	switch {
	case kataMasuk[kata]:
		jenis = "masuk"
	case kataKeluar[kata]:
		jenis = "keluar"
	default:
		return
	}
	if m[4] != "" {
		f, err := strconv.ParseFloat(strings.ReplaceAll(m[3], ",", "."), 64)
		if err != nil {
			return
		}
		jumlah = int64(f * kali[strings.ToLower(m[4])])
	} else {
		jumlah, _ = strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(m[3]), 10, 64)
	}
	ket = strings.Join(strings.Fields(m[2]), " ")
	if ket == "" {
		ket = kata
	}
	return jenis, ket, jumlah, jumlah > 0 && jumlah <= maksUang
}

func (t *Telegram) Tangani(ctx context.Context, m pesan) {
	s := t.S
	teks := strings.TrimSpace(m.Text)
	balas := func(x string) {
		if err := t.Kirim(ctx, m.Chat.ID, x); err != nil {
			slog.Warn("balas telegram", "err", err)
		}
	}
	if kode, ok := strings.CutPrefix(teks, "/start "); ok {
		var tid int64
		err := s.DB.QueryRow(ctx, `DELETE FROM telegram_kode WHERE kode=$1 AND kedaluwarsa > $2 RETURNING toko_id`, strings.TrimSpace(kode), s.Sekarang()).Scan(&tid)
		if err != nil {
			balas("Kode tidak berlaku atau sudah kedaluwarsa. Buat kode baru di Dagangni: Kelola → Toko → Hubungkan Telegram.")
			return
		}
		err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM telegram_chat WHERE chat_id=$1`, m.Chat.ID); err != nil { // satu chat untuk satu toko
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO telegram_chat (toko_id, chat_id) VALUES ($1,$2) ON CONFLICT (toko_id) DO UPDATE SET chat_id=excluded.chat_id, terhubung=now()`, tid, m.Chat.ID)
			return err
		})
		if err != nil {
			balas("Gagal menghubungkan, coba lagi.")
			return
		}
		tk, _ := s.ambilToko(ctx, tid)
		_ = audit(ctx, s.DB, Pengguna{TokoID: tid, Nama: "Telegram"}, "telegram", "chat terhubung")
		balas(fmt.Sprintf("✅ Terhubung ke toko %s.\n\n%s", tk.Nama, bantuan))
		return
	}
	var tid int64
	if err := s.DB.QueryRow(ctx, `SELECT toko_id FROM telegram_chat WHERE chat_id=$1`, m.Chat.ID).Scan(&tid); err != nil {
		balas("Halo! Hubungkan dulu dari aplikasi Dagangni: Kelola → Toko → Hubungkan Telegram.")
		return
	}
	tk, err := s.ambilToko(ctx, tid)
	if err != nil {
		balas("Ada gangguan, coba lagi.")
		return
	}
	bot := Pengguna{TokoID: tid, Nama: "Telegram", KodeToko: tk.Kode}
	low := strings.ToLower(teks)
	switch {
	case low == "/start" || low == "/help" || low == "bantuan" || low == "❓ bantuan":
		balas(bantuan)
	case low == "/kasir":
		balas(fmt.Sprintf("Kode toko: %s\nKasir masuk dengan kode ini + nama + PIN masing-masing.", tk.Kode))
	case low == "rekap" || low == "📊 rekap hari ini":
		h := s.hariIni(tk.Zona)
		balas(t.teksRekap(ctx, tid, h, h, "📊 Rekap hari ini"))
	case low == "rekap minggu" || low == "📈 rekap minggu":
		h := s.hariIni(tk.Zona)
		balas(t.teksRekap(ctx, tid, h.AddDate(0, 0, -6), h, "📈 Rekap 7 hari"))
	case low == "produk" || low == "📦 produk":
		balas(t.teksProduk(ctx, tid))
	case strings.HasPrefix(low, "/pin"):
		_ = t.panggil(ctx, "deleteMessage", map[string]any{"chat_id": m.Chat.ID, "message_id": m.ID}, nil) // PIN jangan tertinggal di riwayat chat
		pin := strings.TrimSpace(strings.TrimPrefix(teks, "/pin"))
		if err := cekPin(pin, "owner"); err != nil {
			balas("❌ " + err.Error() + ". Contoh: /pin 482913")
			return
		}
		h, _ := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
		var nama string
		err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			var uid int64
			if err := tx.QueryRow(ctx, `UPDATE pengguna SET pin_hash=$2 WHERE id=(SELECT id FROM pengguna WHERE toko_id=$1 AND peran='owner' ORDER BY id LIMIT 1) RETURNING id, nama`,
				tid, string(h)).Scan(&uid, &nama); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM sesi WHERE pengguna_id=$1`, uid); err != nil { // semua HP yang login sebagai pemilik keluar
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM login_gagal WHERE k LIKE $1`, "%:"+tk.Kode+"/"+strings.ToLower(nama))
			if err != nil {
				return err
			}
			return audit(ctx, tx, bot, "kasir", "ganti PIN pemilik "+nama+" lewat Telegram")
		})
		if err != nil {
			balas("Gagal mengganti PIN, coba lagi.")
			return
		}
		balas(fmt.Sprintf("✅ PIN pemilik (%s) sudah diganti. Pesanmu sudah dihapus. Masuk ulang di Dagangni dengan PIN baru.", nama))
	case reProduk.MatchString(teks):
		x := reProduk.FindStringSubmatch(teks)
		harga, _ := strconv.ParseInt(strings.ReplaceAll(x[2], ".", ""), 10, 64)
		stok, _ := strconv.Atoi(x[3])
		balas(t.ubahProduk(ctx, bot, strings.TrimSpace(x[1]), harga, stok))
	case reStok.MatchString(teks):
		x := reStok.FindStringSubmatch(teks)
		n, _ := strconv.Atoi(x[2])
		balas(t.ubahStok(ctx, bot, strings.TrimSpace(x[1]), n, strings.ContainsAny(x[2][:1], "+-")))
	default:
		jenis, ket, jumlah, ok := parseCatat(teks)
		if !ok {
			balas("Tidak dikenali. Contoh: beli gula 50rb — atau ketik bantuan.")
			return
		}
		var id int64
		err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `INSERT INTO kas (toko_id, waktu, jenis, keterangan, jumlah) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
				tid, s.Sekarang(), jenis, ket, jumlah).Scan(&id); err != nil {
				return err
			}
			return audit(ctx, tx, bot, "kas", fmt.Sprintf("catat %s #%d %s Rp%d", jenis, id, ket, jumlah))
		})
		if err != nil {
			balas("Gagal mencatat, coba lagi.")
			return
		}
		balas(fmt.Sprintf("✓ Uang %s: %s Rp%s (catatan #%d). Salah? Hapus di Dagangni → Laporan.", jenis, ket, uang(jumlah), id))
	}
}

func (t *Telegram) ubahProduk(ctx context.Context, bot Pengguna, nama string, harga int64, stok int) string {
	if harga < 1 || harga > maksUang || stok > 1_000_000 || len([]rune(nama)) > 40 {
		return "❌ Harga/stok/nama tidak valid"
	}
	err := pgx.BeginFunc(ctx, t.S.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE produk SET harga=$3, stok=$4 WHERE toko_id=$1 AND lower(nama)=lower($2) AND NOT dihapus`, bot.TokoID, nama, harga, stok)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO produk (toko_id, nama, harga, stok, kategori) VALUES ($1,$2,$3,$4,$5)`, bot.TokoID, nama, harga, stok, TebakKategori(nama)); err != nil {
				return err
			}
		}
		return audit(ctx, tx, bot, "produk", fmt.Sprintf("%s Rp%d stok %d", nama, harga, stok))
	})
	if err != nil {
		return "❌ Gagal menyimpan produk"
	}
	return fmt.Sprintf("✓ %s Rp%s, stok %d", nama, uang(harga), stok)
}

func (t *Telegram) ubahStok(ctx context.Context, bot Pengguna, nama string, n int, relatif bool) string {
	var lama, baru int
	var asli string
	err := pgx.BeginFunc(ctx, t.S.DB, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id, nama, stok FROM produk WHERE toko_id=$1 AND lower(nama)=lower($2) AND NOT dihapus FOR UPDATE`, bot.TokoID, nama).Scan(&id, &asli, &lama); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Produk %q tidak ada. Ketik produk untuk melihat daftar", nama)
			}
			return err
		}
		baru = n
		if relatif {
			baru = lama + n
		}
		if baru < 0 || baru > 1_000_000 {
			return gagal("Stok tidak boleh minus (sekarang %d)", lama)
		}
		if _, err := tx.Exec(ctx, `UPDATE produk SET stok=$2 WHERE id=$1`, id, baru); err != nil {
			return err
		}
		return audit(ctx, tx, bot, "stok", fmt.Sprintf("#%d %d -> %d (Telegram)", id, lama, baru))
	})
	if g, ok := isGagal(err); ok {
		return "❌ " + g.Pesan
	}
	if err != nil {
		return "❌ Gagal mengubah stok"
	}
	return fmt.Sprintf("✓ Stok %s sekarang %d", asli, baru)
}

func (t *Telegram) teksProduk(ctx context.Context, tid int64) string {
	rows, err := t.S.DB.Query(ctx, `SELECT nama, harga, stok, aktif FROM produk WHERE toko_id=$1 AND NOT dihapus ORDER BY lower(nama) LIMIT 100`, tid)
	if err != nil {
		return "Ada gangguan, coba lagi."
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var nama string
		var harga int64
		var stok int
		var aktif bool
		if rows.Scan(&nama, &harga, &stok, &aktif) != nil {
			break
		}
		tanda := ""
		if !aktif {
			tanda = " (tidak dijual)"
		} else if stok <= stokMenipis {
			tanda = " ⚠️"
		}
		fmt.Fprintf(&b, "%s — Rp%s — stok %d%s\n", nama, uang(harga), stok, tanda)
	}
	if b.Len() == 0 {
		return "Belum ada produk. Contoh: produk kopi 15000 50"
	}
	return b.String()
}

// teksRekap: ringkasan uang untuk rentang tanggal (zona toko).
func (t *Telegram) teksRekap(ctx context.Context, tid int64, dari, sampai time.Time, judul string) string {
	db := t.S.DB
	var n, omzet, masuk, keluar int64
	_ = db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(total),0) `+filterPesanan, tid, dari, sampai).Scan(&n, &omzet)
	_ = db.QueryRow(ctx, `SELECT COALESCE(SUM(jumlah) FILTER (WHERE jenis='masuk'),0), COALESCE(SUM(jumlah) FILTER (WHERE jenis='keluar'),0)
		FROM kas k JOIN toko t ON t.id=k.toko_id WHERE k.toko_id=$1 AND (k.waktu AT TIME ZONE t.zona)::date BETWEEN $2 AND $3`, tid, dari, sampai).Scan(&masuk, &keluar)
	var b strings.Builder
	tgl := dari.Format("2/1")
	if !dari.Equal(sampai) {
		tgl += "–" + sampai.Format("2/1")
	}
	fmt.Fprintf(&b, "%s (%s)\n\n🧾 %d transaksi · omzet Rp%s\n", judul, tgl, n, uang(omzet))
	if rows, err := db.Query(ctx, `SELECT o.metode, SUM(o.total) `+filterPesanan+` GROUP BY o.metode ORDER BY 2 DESC`, tid, dari, sampai); err == nil {
		for rows.Next() {
			var m string
			var v int64
			if rows.Scan(&m, &v) == nil {
				fmt.Fprintf(&b, "   %s Rp%s\n", namaMetode[m], uang(v))
			}
		}
		rows.Close()
	}
	if masuk > 0 {
		fmt.Fprintf(&b, "➕ Uang masuk lain Rp%s\n", uang(masuk))
	}
	fmt.Fprintf(&b, "➖ Pengeluaran Rp%s\n💰 Bersih Rp%s\n", uang(keluar), uang(omzet+masuk-keluar))
	if !dari.Equal(sampai) { // grafik batang sederhana per hari
		if rows, err := db.Query(ctx, `SELECT ((o.waktu AT TIME ZONE t.zona)::date), SUM(o.total) `+filterPesanan+` GROUP BY 1 ORDER BY 1`, tid, dari, sampai); err == nil {
			per := map[string]int64{}
			var maks int64 = 1
			for rows.Next() {
				var d time.Time
				var v int64
				if rows.Scan(&d, &v) == nil {
					per[d.Format("2006-01-02")] = v
					maks = max(maks, v)
				}
			}
			rows.Close()
			b.WriteString("\n")
			hari := []string{"Min", "Sen", "Sel", "Rab", "Kam", "Jum", "Sab"}
			for d := dari; !d.After(sampai); d = d.AddDate(0, 0, 1) {
				v := per[d.Format("2006-01-02")]
				fmt.Fprintf(&b, "%s %s %s\n", hari[d.Weekday()], strings.Repeat("▇", int(v*10/maks)), uang(v))
			}
		}
	}
	if rows, err := db.Query(ctx, `SELECT i.nama, SUM(i.qty) `+strings.Replace(filterPesanan, "FROM pesanan o", "FROM pesanan_item i JOIN pesanan o ON o.id=i.pesanan_id", 1)+
		` GROUP BY i.nama ORDER BY 2 DESC LIMIT 3`, tid, dari, sampai); err == nil {
		var top []string
		for rows.Next() {
			var nama string
			var q int64
			if rows.Scan(&nama, &q) == nil {
				top = append(top, fmt.Sprintf("%s (%d)", nama, q))
			}
		}
		rows.Close()
		if len(top) > 0 {
			b.WriteString("\n🏆 Terlaris: " + strings.Join(top, ", "))
		}
	}
	return b.String()
}

// klaim: tandai laporan terjadwal sudah dikirim; false bila sudah pernah (mis. setelah restart).
func (t *Telegram) klaim(ctx context.Context, tid int64, jenis string, tgl time.Time) bool {
	tag, err := t.S.DB.Exec(ctx, `INSERT INTO kiriman_terjadwal (toko_id, jenis, tanggal) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, tid, jenis, tgl)
	return err == nil && tag.RowsAffected() == 1
}

// Jadwal: dipanggil tiap menit. Jam mengikuti zona masing-masing toko; jendela 3 jam supaya server yang sempat mati tetap mengirim.
func (t *Telegram) Jadwal(ctx context.Context, now time.Time) {
	rows, err := t.S.DB.Query(ctx, `SELECT t.id, t.zona, c.chat_id FROM toko t JOIN telegram_chat c ON c.toko_id=t.id`)
	if err != nil {
		return
	}
	type tujuan struct {
		id   int64
		zona string
		chat int64
	}
	var semua []tujuan
	for rows.Next() {
		var x tujuan
		if rows.Scan(&x.id, &x.zona, &x.chat) == nil {
			semua = append(semua, x)
		}
	}
	rows.Close()
	for _, x := range semua {
		loc, err := time.LoadLocation(x.zona)
		if err != nil {
			continue
		}
		l := now.In(loc)
		hari := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
		dalam := func(jam int) bool { return l.Hour() >= jam && l.Hour() < jam+3 }
		if dalam(20) && t.klaim(ctx, x.id, "harian", hari) {
			_ = t.Kirim(ctx, x.chat, t.teksRekap(ctx, x.id, hari, hari, "📊 Rekap hari ini"))
		}
		if dalam(8) && t.klaim(ctx, x.id, "stok", hari) {
			if s := t.teksMenipis(ctx, x.id); s != "" {
				_ = t.Kirim(ctx, x.chat, s)
			}
		}
		if l.Weekday() == time.Monday && dalam(7) && t.klaim(ctx, x.id, "mingguan", hari) {
			dari, sampai := hari.AddDate(0, 0, -7), hari.AddDate(0, 0, -1)
			_ = t.Kirim(ctx, x.chat, t.teksRekap(ctx, x.id, dari, sampai, "📈 Rekap minggu lalu"))
			var buf bytes.Buffer
			if err := t.S.tulisCSV(ctx, &buf, x.id, dari, sampai, false); err == nil {
				nama := fmt.Sprintf("transaksi-%s_%s.csv", dari.Format("20060102"), sampai.Format("20060102"))
				_ = t.kirimFile(ctx, x.chat, nama, buf.Bytes(), "Cadangan transaksi minggu lalu (buka di Excel)")
			}
		}
	}
}

func (t *Telegram) teksMenipis(ctx context.Context, tid int64) string {
	rows, err := t.S.DB.Query(ctx, `SELECT nama, stok FROM produk WHERE toko_id=$1 AND aktif AND NOT dihapus AND stok <= $2 ORDER BY stok, lower(nama)`, tid, stokMenipis)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var x []string
	for rows.Next() {
		var nama string
		var stok int
		if rows.Scan(&nama, &stok) == nil {
			x = append(x, fmt.Sprintf("%s (%d)", nama, stok))
		}
	}
	if len(x) == 0 {
		return ""
	}
	return "⚠️ Stok menipis: " + strings.Join(x, ", ") + "\nTambah: stok <nama> +<jumlah>"
}

// ---------- API untuk aplikasi (pemilik) ----------

func (s *Server) telegramStatus(w http.ResponseWriter, r *http.Request) {
	var ada bool
	if err := s.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM telegram_chat WHERE toko_id=$1)`, penggunaDari(r).TokoID).Scan(&ada); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"aktif": s.Bot != nil && s.Bot.Username != "", "terhubung": ada})
}

func (s *Server) telegramKode(w http.ResponseWriter, r *http.Request) {
	if s.Bot == nil || s.Bot.Username == "" {
		tulis(w, 503, map[string]string{"error": "Telegram belum diaktifkan di server"})
		return
	}
	p := penggunaDari(r)
	kode := strings.NewReplacer("-", "a", "_", "b").Replace(acak(12))
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM telegram_kode WHERE toko_id=$1 OR kedaluwarsa < now()`, p.TokoID); err != nil {
		s.salah(w, err)
		return
	}
	if _, err := s.DB.Exec(r.Context(), `INSERT INTO telegram_kode (kode, toko_id, kedaluwarsa) VALUES ($1,$2,$3)`, kode, p.TokoID, s.Sekarang().Add(15*time.Minute)); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]string{"link": "https://t.me/" + s.Bot.Username + "?start=" + kode, "bot": "@" + s.Bot.Username})
}

func (s *Server) telegramPutus(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM telegram_chat WHERE toko_id=$1`, p.TokoID); err != nil {
		s.salah(w, err)
		return
	}
	_ = audit(r.Context(), s.DB, p, "telegram", "chat diputus")
	tulis(w, 200, map[string]bool{"ok": true})
}
