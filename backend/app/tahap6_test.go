package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type tgPalsu struct {
	mu    sync.Mutex
	pesan []string // "chat:teks"
	file  []string
	hapus int
}

func (f *tgPalsu) server(t *testing.T) *httptest.Server {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		metode := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if !strings.Contains(r.URL.Path, "/botTOKEN-RAHASIA/") {
			t.Errorf("token salah di URL: %s", r.URL.Path)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		switch metode {
		case "getMe":
			_, _ = io.WriteString(w, `{"ok":true,"result":{"username":"dagangni_bot"}}`)
			return
		case "sendMessage":
			var b struct {
				ChatID int64  `json:"chat_id"`
				Text   string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&b)
			f.pesan = append(f.pesan, b.Text)
		case "sendDocument":
			_ = r.ParseMultipartForm(1 << 20)
			_, h, _ := r.FormFile("document")
			f.file = append(f.file, h.Filename)
		case "deleteMessage":
			f.hapus++
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
	}))
	t.Cleanup(hs.Close)
	return hs
}

func (f *tgPalsu) terakhir() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.pesan) == 0 {
		return ""
	}
	return f.pesan[len(f.pesan)-1]
}

func TestParseCatatSamaDenganLaporin(t *testing.T) {
	for teks, harus := range map[string][3]any{
		"jual 2 kopi 30000":           {"masuk", "2 kopi", int64(30000)},
		"beli gula 50k":               {"keluar", "gula", int64(50000)},
		"beli gula 50.000":            {"keluar", "gula", int64(50000)},
		"  jual   2   kopi    30000 ": {"masuk", "2 kopi", int64(30000)},
		"Jual nasi 1,5jt":             {"masuk", "nasi", int64(1500000)},
		"terima titipan 100rb":        {"masuk", "titipan", int64(100000)},
	} {
		j, k, n, ok := parseCatat(teks)
		if !ok || j != harus[0] || k != harus[1] || n != harus[2] {
			t.Fatalf("%q → %s %q %d %v", teks, j, k, n, ok)
		}
	}
	for _, salah := range []string{"beli gula -50000", "beli gula 0", "halo", "halo dunia 5000"} {
		if _, _, _, ok := parseCatat(salah); ok {
			t.Fatalf("%q harus ditolak", salah)
		}
	}
}

func TestTelegram(t *testing.T) {
	srv, hs, _ := siap(t)
	f := &tgPalsu{}
	tg := f.server(t)
	bot := BaruTelegram("TOKEN-RAHASIA", srv)
	bot.API = tg.URL
	srv.Bot = bot
	srv.Notif = bot.KabariToko
	ctx := context.Background()
	if err := bot.panggil(ctx, "getMe", map[string]any{}, &struct {
		Username *string `json:"username"`
	}{&bot.Username}); err != nil || bot.Username != "dagangni_bot" {
		t.Fatal(err, bot.Username)
	}
	kirim := func(chat int64, teks string) string {
		m := pesan{ID: 7, Text: teks}
		m.Chat.ID, m.Chat.Type = chat, "private"
		bot.Tangani(ctx, m)
		return f.terakhir()
	}

	o := baru(t, hs, "1.1.1.1")
	o.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Warung Zalld", "nama": "Zalld", "pin": "123456"})
	if st := o.wajib(200, "/api/telegram", nil); st["aktif"] != true || st["terhubung"] != false {
		t.Fatal(st)
	}
	if !strings.Contains(kirim(111, "rekap"), "Hubungkan dulu") {
		t.Fatal("chat belum terhubung tidak boleh melihat apa pun")
	}
	link := o.wajib(200, "/api/telegram/kode", map[string]any{})["link"].(string)
	u, _ := url.Parse(link)
	kode := u.Query().Get("start")
	if u.Host != "t.me" || len(kode) < 12 {
		t.Fatal(link)
	}
	if !strings.Contains(kirim(111, "/start salah-kode"), "tidak berlaku") {
		t.Fatal(f.terakhir())
	}
	if !strings.Contains(kirim(111, "/start "+kode), "Terhubung ke toko Warung Zalld") {
		t.Fatal(f.terakhir())
	}
	if !strings.Contains(kirim(222, "/start "+kode), "tidak berlaku") { // sekali pakai
		t.Fatal(f.terakhir())
	}
	if st := o.wajib(200, "/api/telegram", nil); st["terhubung"] != true {
		t.Fatal(st)
	}

	// produk & stok lewat chat
	if r := kirim(111, "produk Es Teh 4.000 10"); !strings.Contains(r, "✓ Es Teh Rp4.000, stok 10") {
		t.Fatal(r)
	}
	if r := kirim(111, "stok es teh +5"); !strings.Contains(r, "sekarang 15") {
		t.Fatal(r)
	}
	if r := kirim(111, "stok es teh -100"); !strings.Contains(r, "tidak boleh minus") {
		t.Fatal(r)
	}
	if r := kirim(111, "stok kopi 3"); !strings.Contains(r, "tidak ada") {
		t.Fatal(r)
	}
	p := o.wajib(200, "/api/produk", nil)["produk"].([]any)[0].(map[string]any)
	if p["kategori"] != "Minuman" || angka(p["stok"]) != 15 {
		t.Fatal(p)
	}
	if r := kirim(111, "📦 Produk"); !strings.Contains(r, "Es Teh — Rp4.000 — stok 15") {
		t.Fatal(r)
	}

	// catat uang + rekap
	if r := kirim(111, "beli gula 50rb"); !strings.Contains(r, "Uang keluar: gula Rp50.000") {
		t.Fatal(r)
	}
	o.wajib(200, "/api/pesanan", map[string]any{"items": []any{map[string]any{"id": p["id"], "qty": 3}}, "metode": "qris"})
	r := kirim(111, "📊 Rekap hari ini")
	for _, harus := range []string{"1 transaksi · omzet Rp12.000", "QRIS Rp12.000", "Pengeluaran Rp50.000", "Bersih Rp-38.000", "Es Teh (3)"} {
		if !strings.Contains(r, harus) {
			t.Fatalf("rekap tanpa %q:\n%s", harus, r)
		}
	}
	if r := kirim(111, "rekap minggu"); !strings.Contains(r, "Rekap 7 hari") || strings.Count(r, "\n") < 10 {
		t.Fatal(r)
	}

	// lupa PIN: /pin di chat terhubung mengganti PIN pemilik, pesan dihapus, sesi lama keluar
	if r := kirim(111, "/pin 12"); !strings.Contains(r, "6-8 angka") {
		t.Fatal(r)
	}
	if r := kirim(111, "/pin 778899"); !strings.Contains(r, "sudah diganti") || f.hapus != 2 {
		t.Fatal(r, f.hapus)
	}
	o.wajib(401, "/api/me", nil)
	o.wajib(200, "/api/login", map[string]any{"kode_toko": "warung-zalld", "nama": "Zalld", "pin": "778899"})

	// kabar ke pemilik (mis. pesanan pelanggan / keamanan) sampai ke chat
	srv.Notif(1, "uji kabar")
	for i := 0; i < 50 && f.terakhir() != "uji kabar"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if f.terakhir() != "uji kabar" {
		t.Fatal("kabar tidak terkirim")
	}

	// jadwal: Senin 20:30 WIB → rekap harian sekali saja; Senin 07:10 → mingguan + file CSV
	n := len(f.pesan)
	senin2030 := time.Date(2026, 11, 23, 13, 30, 0, 0, time.UTC)
	bot.Jadwal(ctx, senin2030)
	bot.Jadwal(ctx, senin2030.Add(time.Minute))
	if len(f.pesan) != n+1 || !strings.Contains(f.terakhir(), "Rekap hari ini") {
		t.Fatal(f.pesan[n:])
	}
	bot.Jadwal(ctx, time.Date(2026, 11, 23, 0, 10, 0, 0, time.UTC)) // 07:10 WIB
	bot.Jadwal(ctx, time.Date(2026, 11, 23, 0, 11, 0, 0, time.UTC))
	if len(f.file) != 1 || !strings.HasPrefix(f.file[0], "transaksi-20261116_20261122") {
		t.Fatal(f.file)
	}

	// toko lain: chat-nya tidak bisa menyentuh toko ini; putus = berhenti menerima
	b := baru(t, hs, "2.2.2.2")
	b.wajib(200, "/api/daftar", map[string]any{"nama_toko": "Lain", "nama": "L", "pin": "222222"})
	kb := b.wajib(200, "/api/telegram/kode", map[string]any{})["link"].(string)
	kirim(333, "/start "+kb[strings.Index(kb, "start=")+6:])
	if r := kirim(333, "produk"); strings.Contains(r, "Es Teh") {
		t.Fatal("toko lain melihat produk toko ini", r)
	}
	o.wajib(200, "/api/telegram/putus", map[string]any{})
	if r := kirim(111, "rekap"); !strings.Contains(r, "Hubungkan dulu") {
		t.Fatal(r)
	}
}
