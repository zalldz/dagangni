package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct {
	DB           *pgxpool.Pool
	Sekarang     func() time.Time
	CookieSecure bool                            // true bila hanya diakses lewat HTTPS (produksi)
	Notif        func(tokoID int64, teks string) // kabar ke pemilik (Telegram, tahap 6); nil = diam
	Web          http.Handler                    // tampilan (frontend yang dibundel); nil = hanya API
	Bot          *Telegram                       // nil = Telegram tidak aktif
	KodeLaporin  string                          // kode toko hasil impor laporin: alamat lama /pos/... diarahkan ke sini
}

// Pengguna yang sedang login, dipasang oleh perlu().
type Pengguna struct {
	ID       int64  `json:"id"`
	TokoID   int64  `json:"toko_id"`
	Nama     string `json:"nama"`
	Peran    string `json:"peran"`
	KodeToko string `json:"kode_toko"`
	NamaToko string `json:"nama_toko"`
}

type kunciCtx struct{}

func penggunaDari(r *http.Request) Pengguna { return r.Context().Value(kunciCtx{}).(Pengguna) }

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/sehat", func(w http.ResponseWriter, r *http.Request) { // untuk pemantauan: server & database hidup
		if err := s.DB.Ping(r.Context()); err != nil {
			tulis(w, 503, map[string]string{"status": "database tidak terjangkau"})
			return
		}
		tulis(w, 200, map[string]string{"status": "ok"})
	})
	m.HandleFunc("GET /api/super/siapkan", s.superSiapkanInfo)
	m.HandleFunc("POST /api/super/siapkan", s.superSiapkan)
	m.HandleFunc("POST /api/super/masuk", s.superMasuk)
	m.HandleFunc("POST /api/super/keluar", s.superKeluar)
	m.HandleFunc("GET /api/super/aku", s.perluSuper(s.superAku))
	m.HandleFunc("GET /api/super/toko", s.perluSuper(s.superToko))
	m.HandleFunc("GET /api/super/toko/{id}/pengguna", s.perluSuper(s.superPengguna))
	m.HandleFunc("POST /api/super/toko/{id}", s.perluSuper(s.superTokoAksi))
	m.HandleFunc("POST /api/super/pengguna/{id}", s.perluSuper(s.superPenggunaAksi))
	m.HandleFunc("GET /api/super/audit", s.perluSuper(s.superAudit))
	m.HandleFunc("POST /api/daftar", s.daftar)
	m.HandleFunc("POST /api/login", s.login)
	m.HandleFunc("POST /api/logout", s.logout)
	m.HandleFunc("GET /api/me", s.perlu("", s.me))
	m.HandleFunc("GET /api/kasir", s.perlu("owner", s.kasirDaftar))
	m.HandleFunc("POST /api/kasir", s.perlu("owner", s.kasirBaru))
	m.HandleFunc("POST /api/kasir/{id}", s.perlu("owner", s.kasirUbah))

	m.HandleFunc("GET /api/produk", s.perlu("", s.produkDaftar))
	m.HandleFunc("POST /api/produk", s.perlu("owner", s.produkSimpan))
	m.HandleFunc("POST /api/produk/{id}/stok", s.perlu("owner", s.produkStok))
	m.HandleFunc("POST /api/produk/{id}/hapus", s.perlu("owner", s.produkHapus))

	m.HandleFunc("POST /api/pesanan", s.perlu("", s.pesananBuat))
	m.HandleFunc("GET /api/pesanan", s.perlu("", s.pesananDaftar))
	m.HandleFunc("POST /api/pesanan/{id}/batal", s.perlu("owner", s.pesananBatal))
	m.HandleFunc("POST /api/pesanan/{id}/metode", s.perlu("owner", s.pesananMetode))
	m.HandleFunc("GET /api/pesanan/{id}/struk", s.perlu("", s.struk))
	m.HandleFunc("GET /api/pesanan/{id}/struk.bin", s.perlu("", s.strukBin))
	m.HandleFunc("GET /api/qris.png", s.perlu("", s.qrisPNG))
	m.HandleFunc("POST /api/toko/qris", s.perlu("owner", s.tokoQRIS))

	m.HandleFunc("GET /api/publik/toko/{kode}/menu", s.menuPublik)
	m.HandleFunc("POST /api/publik/toko/{kode}/pesan", s.pesanPublik)
	m.HandleFunc("GET /api/publik/pesanan/{kode}", s.statusPublik)
	m.HandleFunc("GET /api/publik/pesanan/{kode}/qris.png", s.qrisPublik)
	m.HandleFunc("GET /api/foto/{id}", s.foto)
	m.HandleFunc("GET /api/masuk", s.perlu("", s.masukDaftar))
	m.HandleFunc("POST /api/masuk/{id}", s.perlu("", s.masukUbah))
	m.HandleFunc("POST /api/produk/{id}/foto", s.perlu("owner", s.fotoSimpan))
	m.HandleFunc("GET /api/meja/qr.png", s.perlu("owner", s.mejaQR))
	m.HandleFunc("GET /api/telegram", s.perlu("owner", s.telegramStatus))
	m.HandleFunc("POST /api/telegram/kode", s.perlu("owner", s.telegramKode))
	m.HandleFunc("POST /api/telegram/putus", s.perlu("owner", s.telegramPutus))

	m.HandleFunc("GET /api/toko", s.perlu("owner", s.tokoBaca))
	m.HandleFunc("POST /api/toko", s.perlu("owner", s.tokoSimpan))
	m.HandleFunc("GET /api/audit", s.perlu("owner", s.auditDaftar))

	m.HandleFunc("POST /api/shift/buka", s.perlu("", s.shiftBuka))
	m.HandleFunc("POST /api/shift/tutup", s.perlu("", s.shiftTutup))
	m.HandleFunc("GET /api/shift", s.perlu("owner", s.shiftDaftar))
	m.HandleFunc("POST /api/shift/{id}/koreksi", s.perlu("owner", s.shiftKoreksi))

	m.HandleFunc("POST /api/kas", s.perlu("", s.kasTambah))
	m.HandleFunc("GET /api/kas", s.perlu("owner", s.kasDaftar))
	m.HandleFunc("POST /api/kas/{id}/hapus", s.perlu("owner", s.kasHapus))

	m.HandleFunc("GET /api/laporan", s.perlu("owner", s.laporan))
	m.HandleFunc("GET /api/ekspor.csv", s.perlu("owner", s.ekspor))
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		tulis(w, 404, map[string]string{"error": "Tidak ditemukan"})
	})
	if s.KodeLaporin != "" {
		s.pasangAlamatLama(m, s.KodeLaporin)
	}
	if s.Web != nil {
		m.Handle("/", s.Web)
	}
	return s.header(m)
}

func (s *Server) header(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "private, no-store") // data toko jangan disimpan CDN
		}
		if r.Method == http.MethodPost {
			// hanya JSON: form lintas-situs (CSRF) tidak bisa mengirim application/json tanpa preflight
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
				tulis(w, 415, map[string]string{"error": "Harus JSON"})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20) // cukup untuk foto produk/QRIS yang sudah dikecilkan di HP
		}
		h.ServeHTTP(w, r)
	})
}

const namaCookie = "dg_sesi"

func (s *Server) perlu(peran string, f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(namaCookie)
		if err != nil {
			tulis(w, 401, map[string]string{"error": "Belum login"})
			return
		}
		h := sha256.Sum256([]byte(c.Value))
		var p Pengguna
		// sesi berlaku hanya bila pengguna masih aktif; sesi diperpanjang (geser) setiap dipakai
		err = s.DB.QueryRow(r.Context(), `
			UPDATE sesi SET kedaluwarsa = $2 FROM pengguna u JOIN toko t ON t.id = u.toko_id
			WHERE sesi.token_hash = $1 AND sesi.kedaluwarsa > now() AND u.id = sesi.pengguna_id AND u.aktif AND t.aktif
			RETURNING u.id, u.toko_id, u.nama, u.peran, t.kode, t.nama`, h[:], s.Sekarang().Add(umurSesi)).
			Scan(&p.ID, &p.TokoID, &p.Nama, &p.Peran, &p.KodeToko, &p.NamaToko)
		if errors.Is(err, pgx.ErrNoRows) {
			tulis(w, 401, map[string]string{"error": "Belum login"})
			return
		}
		if err != nil {
			s.salah(w, err)
			return
		}
		if peran != "" && p.Peran != peran {
			tulis(w, 403, map[string]string{"error": "Khusus pemilik toko"})
			return
		}
		f(w, r.WithContext(context.WithValue(r.Context(), kunciCtx{}, p)))
	}
}

func tulis(w http.ResponseWriter, kode int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(kode)
	_ = json.NewEncoder(w).Encode(v)
}

func baca(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return gagal("Data tidak valid")
	}
	return nil
}

// salah: Gagal → 400 dengan pesannya; selain itu 500 tanpa membocorkan detail.
func (s *Server) salah(w http.ResponseWriter, err error) {
	if g, ok := isGagal(err); ok {
		tulis(w, 400, map[string]string{"error": g.Pesan})
		return
	}
	slog.Error("server", "err", err)
	tulis(w, 500, map[string]string{"error": "Ada gangguan, coba lagi"})
}

// ipKlien: di belakang cloudflared semua request datang dari loopback; IP asli di CF-Connecting-IP,
// yang hanya dipercaya dari loopback sehingga tidak bisa dipalsukan dari luar.
func ipKlien(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if cf := r.Header.Get("CF-Connecting-IP"); cf != "" && (ip == "127.0.0.1" || ip == "::1") {
		return cf
	}
	return ip
}

// pelaksana: pool atau transaksi, supaya audit ikut transaksi yang sedang berjalan.
type pelaksana interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func audit(ctx context.Context, q pelaksana, p Pengguna, aksi, detail string) error {
	_, err := q.Exec(ctx, `INSERT INTO audit (toko_id, pengguna, aksi, detail) VALUES ($1,$2,$3,$4)`, p.TokoID, p.Nama, aksi, detail)
	return err
}
