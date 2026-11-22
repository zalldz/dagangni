package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	qr "github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
)

// Superadmin mengelola semua toko. Lapisan pengaman: password >= 12 huruf + kode 2FA (TOTP) saat masuk,
// kode 2FA baru lagi untuk aksi yang menghapus/mengganti PIN, sesi pendek, batas salah ketat, log tersendiri.

const (
	cookieSuper     = "dg_super"
	umurSuper       = 30 * time.Minute
	mutlakSuper     = 8 * time.Hour
	pesanSuperSalah = "Nama, password, atau kode 2FA salah"
)

var reNamaSuper = regexp.MustCompile(`^[a-z0-9]{3,30}$`)

type Super struct {
	ID   int64
	Nama string
}

type kunciSuper struct{}

func superDari(r *http.Request) Super { return r.Context().Value(kunciSuper{}).(Super) }

// BuatSuperadmin (dari server, CLI): akun baru atau penyiapan ulang (mis. HP 2FA hilang). Kembalikan token penyiapan 30 menit.
func BuatSuperadmin(ctx context.Context, q kueri, nama string) (string, error) {
	nama = strings.ToLower(strings.TrimSpace(nama))
	if !reNamaSuper.MatchString(nama) {
		return "", fmt.Errorf("nama superadmin 3-30 huruf kecil/angka")
	}
	tok := acak(32)
	_, err := q.Exec(ctx, `INSERT INTO superadmin (nama, totp_rahasia, siap_token, siap_sampai) VALUES ($1,$2,$3,now() + interval '30 minutes')
		ON CONFLICT (nama) DO UPDATE SET pass_hash=NULL, totp_rahasia=excluded.totp_rahasia, totp_akhir=0, siap_token=excluded.siap_token, siap_sampai=excluded.siap_sampai, aktif=true`,
		nama, rahasiaTOTP(), hash(tok))
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `DELETE FROM sesi_super WHERE superadmin_id=(SELECT id FROM superadmin WHERE nama=$1)`, nama) // penyiapan ulang = semua sesi lama keluar
	return tok, err
}

func (s *Server) auditSuper(ctx context.Context, q pelaksana, nama, aksi, detail string, r *http.Request) {
	_, _ = q.Exec(ctx, `INSERT INTO audit_super (superadmin, aksi, detail, ip) VALUES ($1,$2,$3,$4)`, nama, aksi, detail, ipKlien(r))
}

// pakaiTOTP: kode harus cocok DAN lebih baru dari kode terakhir yang dipakai akun ini (tidak bisa diputar ulang).
func pakaiTOTP(ctx context.Context, q kueri, id int64, rahasia, kode string, now time.Time) bool {
	langkah, ok := cekTOTP(rahasia, kode, now)
	if !ok {
		return false
	}
	tag, err := q.Exec(ctx, `UPDATE superadmin SET totp_akhir=$2 WHERE id=$1 AND totp_akhir < $2`, id, langkah)
	return err == nil && tag.RowsAffected() == 1
}

func (s *Server) sesiSuper(ctx context.Context, w http.ResponseWriter, id int64) error {
	tok := acak(32)
	now := s.Sekarang()
	if _, err := s.DB.Exec(ctx, `INSERT INTO sesi_super (token_hash, superadmin_id, kedaluwarsa, mutlak) VALUES ($1,$2,$3,$4)`,
		hash(tok), id, now.Add(umurSuper), now.Add(mutlakSuper)); err != nil {
		return err
	}
	// Path /api/super saja + SameSite=Strict: cookie superadmin tidak ikut ke API toko maupun dari situs lain
	http.SetCookie(w, &http.Cookie{Name: cookieSuper, Value: tok, Path: "/api/super", MaxAge: int(mutlakSuper.Seconds()),
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteStrictMode})
	return nil
}

func (s *Server) perluSuper(f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieSuper)
		if err != nil {
			tulis(w, 401, map[string]string{"error": "Belum masuk"})
			return
		}
		var sa Super
		now := s.Sekarang()
		err = s.DB.QueryRow(r.Context(), `UPDATE sesi_super SET kedaluwarsa = LEAST($2, mutlak) FROM superadmin a
			WHERE sesi_super.token_hash=$1 AND sesi_super.kedaluwarsa > $3 AND sesi_super.mutlak > $3 AND a.id=sesi_super.superadmin_id AND a.aktif
			RETURNING a.id, a.nama`, hash(c.Value), now.Add(umurSuper), now).Scan(&sa.ID, &sa.Nama)
		if errors.Is(err, pgx.ErrNoRows) {
			tulis(w, 401, map[string]string{"error": "Sesi habis, masuk lagi"})
			return
		}
		if err != nil {
			s.salah(w, err)
			return
		}
		f(w, r.WithContext(context.WithValue(r.Context(), kunciSuper{}, sa)))
	}
}

// ---------- penyiapan & masuk ----------

func (s *Server) superSiapkanInfo(w http.ResponseWriter, r *http.Request) {
	var nama, rahasia string
	err := s.DB.QueryRow(r.Context(), `SELECT nama, totp_rahasia FROM superadmin WHERE siap_token=$1 AND siap_sampai > $2 AND pass_hash IS NULL`,
		hash(r.URL.Query().Get("token")), s.Sekarang()).Scan(&nama, &rahasia)
	if err != nil {
		tulis(w, 404, map[string]string{"error": "Link penyiapan tidak berlaku. Buat ulang dari server."})
		return
	}
	uri := uriTOTP(nama, rahasia)
	png, _ := qr.Encode(uri, qr.Medium, 320)
	tulis(w, 200, map[string]string{"nama": nama, "rahasia": rahasia, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}

func cekPassword(p string) error {
	if utf8.RuneCountInString(p) < 12 || len(p) > 200 {
		return gagal("Password minimal 12 huruf (boleh kalimat, mis. 'kopi susu pagi hari 2026')")
	}
	return nil
}

func (s *Server) superSiapkan(w http.ResponseWriter, r *http.Request) {
	var d struct{ Token, Password, Kode string }
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	if err := cekPassword(d.Password); err != nil {
		s.salah(w, err)
		return
	}
	ctx := r.Context()
	var id int64
	var nama, rahasia string
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id, nama, totp_rahasia FROM superadmin WHERE siap_token=$1 AND siap_sampai > $2 AND pass_hash IS NULL FOR UPDATE`,
			hash(d.Token), s.Sekarang()).Scan(&id, &nama, &rahasia); err != nil {
			return gagal("Link penyiapan tidak berlaku. Buat ulang dari server.")
		}
		if !pakaiTOTP(ctx, tx, id, rahasia, d.Kode, s.Sekarang()) { // bukti aplikasi 2FA sudah tersimpan dengan benar
			return gagal("Kode 2FA salah. Pastikan jam HP otomatis, lalu coba kode terbaru.")
		}
		ph, err := bcrypt.GenerateFromPassword([]byte(d.Password), 12)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE superadmin SET pass_hash=$2, siap_token=NULL, siap_sampai=NULL WHERE id=$1`, id, string(ph))
		return err
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	s.auditSuper(ctx, s.DB, nama, "penyiapan", "password & 2FA diatur", r)
	if err := s.sesiSuper(ctx, w, id); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]string{"nama": nama})
}

var hashSuperPalsu, _ = bcrypt.GenerateFromPassword([]byte("bukan-password-siapa-pun"), 12)

func (s *Server) superMasuk(w http.ResponseWriter, r *http.Request) {
	var d struct{ Nama, Password, Kode string }
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	ctx := r.Context()
	nama := strings.ToLower(strings.TrimSpace(d.Nama))
	if len(nama) > 30 {
		nama = nama[:30]
	}
	kIP, kN, kH := "ip:sa/"+ipKlien(r), "n:sa/"+nama, "h:sa/"+nama
	// per IP ketat; per nama longgar: 2FA sudah membuat tebakan mustahil, dan batas per nama yang ketat
	// justru bisa dipakai orang lain untuk mengunci superadmin keluar
	if kunci, err := s.terkunci(ctx, map[string]int{kIP: 5, kN: 30, kH: 100}); err != nil || kunci {
		if err != nil {
			s.salah(w, err)
		} else {
			tulis(w, 429, map[string]string{"error": "Terlalu banyak percobaan. Coba lagi nanti."})
		}
		return
	}
	var id int64
	var ph, rahasia *string
	err := s.DB.QueryRow(ctx, `SELECT id, pass_hash, totp_rahasia FROM superadmin WHERE nama=$1 AND aktif`, nama).Scan(&id, &ph, &rahasia)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.salah(w, err)
		return
	}
	h := string(hashSuperPalsu)
	if ph != nil {
		h = *ph
	}
	ok := bcrypt.CompareHashAndPassword([]byte(h), []byte(d.Password)) == nil && ph != nil && rahasia != nil // waktu respons sama walau nama tidak ada
	ok = ok && pakaiTOTP(ctx, s.DB, id, *rahasia, d.Kode, s.Sekarang())
	if !ok {
		if _, err := s.catatGagal(ctx, kIP, kN, kH); err != nil {
			s.salah(w, err)
			return
		}
		s.auditSuper(ctx, s.DB, nama, "gagal masuk", "", r)
		tulis(w, 401, map[string]string{"error": pesanSuperSalah})
		return
	}
	_, _ = s.DB.Exec(ctx, `DELETE FROM login_gagal WHERE k=$1`, kIP)
	s.auditSuper(ctx, s.DB, nama, "masuk", "", r)
	if err := s.sesiSuper(ctx, w, id); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]string{"nama": nama})
}

func (s *Server) superKeluar(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieSuper); err == nil {
		_, _ = s.DB.Exec(r.Context(), `DELETE FROM sesi_super WHERE token_hash=$1`, hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieSuper, Value: "", Path: "/api/super", MaxAge: -1, HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteStrictMode})
	tulis(w, 200, map[string]bool{"ok": true})
}

func (s *Server) superAku(w http.ResponseWriter, r *http.Request) {
	tulis(w, 200, map[string]string{"nama": superDari(r).Nama})
}

// ---------- kelola ----------

func (s *Server) superToko(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT t.id, t.kode, t.nama, t.dibuat, t.aktif,
		(SELECT COUNT(*) FROM pengguna WHERE toko_id=t.id),
		(SELECT COUNT(*) FROM produk WHERE toko_id=t.id AND NOT dihapus),
		(SELECT COUNT(*) FROM pesanan WHERE toko_id=t.id),
		(SELECT MAX(waktu) FROM pesanan WHERE toko_id=t.id),
		EXISTS (SELECT 1 FROM telegram_chat WHERE toko_id=t.id)
		FROM toko t ORDER BY t.id DESC`)
	if err != nil {
		s.salah(w, err)
		return
	}
	type baris struct {
		ID        int64      `json:"id"`
		Kode      string     `json:"kode"`
		Nama      string     `json:"nama"`
		Dibuat    time.Time  `json:"dibuat"`
		Aktif     bool       `json:"aktif"`
		Pengguna  int        `json:"pengguna"`
		Produk    int        `json:"produk"`
		Transaksi int        `json:"transaksi"`
		Terakhir  *time.Time `json:"terakhir"`
		Telegram  bool       `json:"telegram"`
	}
	daftar, err := pgx.CollectRows(rows, pgx.RowToStructByPos[baris])
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"toko": daftar})
}

func (s *Server) superPengguna(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	if err != nil {
		s.salah(w, err)
		return
	}
	rows, err := s.DB.Query(r.Context(), `SELECT u.id, u.nama, u.peran, u.aktif, u.dibuat,
		(SELECT COUNT(*) FROM pesanan WHERE pengguna_id=u.id) + (SELECT COUNT(*) FROM shift WHERE pengguna_id=u.id)
		FROM pengguna u WHERE u.toko_id=$1 ORDER BY u.peran DESC, lower(u.nama)`, id)
	if err != nil {
		s.salah(w, err)
		return
	}
	type baris struct {
		ID      int64     `json:"id"`
		Nama    string    `json:"nama"`
		Peran   string    `json:"peran"`
		Aktif   bool      `json:"aktif"`
		Dibuat  time.Time `json:"dibuat"`
		Riwayat int       `json:"riwayat"`
	}
	daftar, err := pgx.CollectRows(rows, pgx.RowToStructByPos[baris])
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"pengguna": daftar})
}

// stepUp: aksi berbahaya wajib kode 2FA baru (bukan sekadar sesi yang sedang terbuka).
func (s *Server) stepUp(ctx context.Context, q kueri, sa Super, kode string) error {
	var rahasia string
	if err := q.QueryRow(ctx, `SELECT totp_rahasia FROM superadmin WHERE id=$1`, sa.ID).Scan(&rahasia); err != nil {
		return err
	}
	if !pakaiTOTP(ctx, q, sa.ID, rahasia, kode, s.Sekarang()) {
		return gagal("Kode 2FA salah atau sudah dipakai. Tunggu kode berikutnya.")
	}
	return nil
}

func (s *Server) superTokoAksi(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct {
		Aksi       string `json:"aksi"` // bekukan | aktifkan | hapus
		Konfirmasi string `json:"konfirmasi"`
		Kode2FA    string `json:"kode_2fa"`
	}
	if err == nil {
		err = baca(r, &d)
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	sa := superDari(r)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var kode, nama string
		if err := tx.QueryRow(ctx, `SELECT kode, nama FROM toko WHERE id=$1 FOR UPDATE`, id).Scan(&kode, &nama); err != nil {
			return gagal("Toko tidak ada")
		}
		switch d.Aksi {
		case "bekukan", "aktifkan":
			if _, err := tx.Exec(ctx, `UPDATE toko SET aktif=$2 WHERE id=$1`, id, d.Aksi == "aktifkan"); err != nil {
				return err
			}
			if d.Aksi == "bekukan" { // semua HP toko ini langsung keluar
				if _, err := tx.Exec(ctx, `DELETE FROM sesi WHERE pengguna_id IN (SELECT id FROM pengguna WHERE toko_id=$1)`, id); err != nil {
					return err
				}
			}
		case "hapus":
			if d.Konfirmasi != kode {
				return gagal("Ketik kode toko %q persis untuk konfirmasi", kode)
			}
			if err := s.stepUp(ctx, tx, sa, d.Kode2FA); err != nil {
				return err
			}
			// urutan eksplisit dari data paling ujung: rincian transaksi merujuk produk & transaksi,
			// transaksi/kas merujuk shift & pengguna — hapus berantai otomatis tidak menjamin urutan ini
			for _, q := range []string{
				`DELETE FROM pesanan_masuk WHERE toko_id=$1`,
				`DELETE FROM pesanan_item WHERE pesanan_id IN (SELECT id FROM pesanan WHERE toko_id=$1)`,
				`DELETE FROM pesanan WHERE toko_id=$1`,
				`DELETE FROM kas WHERE toko_id=$1`,
				`DELETE FROM shift WHERE toko_id=$1`,
				`DELETE FROM toko WHERE id=$1`, // sisanya (produk, foto, pengguna, sesi, audit, telegram) ikut terhapus
			} {
				if _, err := tx.Exec(ctx, q, id); err != nil {
					return err
				}
			}
		default:
			return gagal("Aksi tidak dikenal")
		}
		s.auditSuper(ctx, tx, sa.Nama, d.Aksi+" toko", fmt.Sprintf("#%d %s (%s)", id, kode, nama), r)
		return nil
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

func pinAcak(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		d, _ := rand.Int(rand.Reader, big.NewInt(10))
		b.WriteString(d.String())
	}
	return b.String()
}

func (s *Server) superPenggunaAksi(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct {
		Aksi    string `json:"aksi"` // nonaktifkan | aktifkan | reset_pin | hapus
		Kode2FA string `json:"kode_2fa"`
	}
	if err == nil {
		err = baca(r, &d)
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	sa := superDari(r)
	ctx := r.Context()
	pinBaru := ""
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var nama, peran, kodeToko string
		var tokoID int64
		if err := tx.QueryRow(ctx, `SELECT u.nama, u.peran, u.toko_id, t.kode FROM pengguna u JOIN toko t ON t.id=u.toko_id WHERE u.id=$1 FOR UPDATE OF u`, id).
			Scan(&nama, &peran, &tokoID, &kodeToko); err != nil {
			return gagal("Pengguna tidak ada")
		}
		var pemilikLain int
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM pengguna WHERE toko_id=$1 AND peran='owner' AND aktif AND id<>$2`, tokoID, id).Scan(&pemilikLain)
		switch d.Aksi {
		case "nonaktifkan", "aktifkan":
			if d.Aksi == "nonaktifkan" && peran == "owner" && pemilikLain == 0 {
				return gagal("Ini satu-satunya pemilik toko. Bekukan tokonya saja bila perlu")
			}
			if _, err := tx.Exec(ctx, `UPDATE pengguna SET aktif=$2 WHERE id=$1`, id, d.Aksi == "aktifkan"); err != nil {
				return err
			}
			if d.Aksi == "nonaktifkan" {
				if _, err := tx.Exec(ctx, `DELETE FROM sesi WHERE pengguna_id=$1`, id); err != nil {
					return err
				}
			}
		case "reset_pin":
			if err := s.stepUp(ctx, tx, sa, d.Kode2FA); err != nil {
				return err
			}
			pinBaru = pinAcak(6)
			ph, _ := bcrypt.GenerateFromPassword([]byte(pinBaru), bcrypt.DefaultCost)
			if _, err := tx.Exec(ctx, `UPDATE pengguna SET pin_hash=$2 WHERE id=$1`, id, string(ph)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM sesi WHERE pengguna_id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM login_gagal WHERE k LIKE $1`, "%:"+kodeToko+"/"+strings.ToLower(nama)); err != nil {
				return err
			}
		case "hapus":
			if peran == "owner" && pemilikLain == 0 {
				return gagal("Ini satu-satunya pemilik toko. Hapus tokonya bila memang tidak dipakai")
			}
			var riwayat int
			_ = tx.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM pesanan WHERE pengguna_id=$1) + (SELECT COUNT(*) FROM shift WHERE pengguna_id=$1)`, id).Scan(&riwayat)
			if riwayat > 0 {
				return gagal("%s punya riwayat transaksi/shift: nonaktifkan saja supaya laporan tetap utuh", nama)
			}
			if err := s.stepUp(ctx, tx, sa, d.Kode2FA); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE kas SET pengguna_id=NULL WHERE pengguna_id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM pengguna WHERE id=$1`, id); err != nil {
				return err
			}
		default:
			return gagal("Aksi tidak dikenal")
		}
		s.auditSuper(ctx, tx, sa.Nama, d.Aksi+" pengguna", fmt.Sprintf("#%d %s (%s, toko %s)", id, nama, peran, kodeToko), r)
		_ = audit(ctx, tx, Pengguna{TokoID: tokoID, Nama: "superadmin"}, "kasir", d.Aksi+" "+nama)
		return nil
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]string{"pin_baru": pinBaru}) // ditampilkan sekali, tidak disimpan di mana pun
}

func (s *Server) superAudit(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT waktu, superadmin, aksi, detail, ip FROM audit_super ORDER BY id DESC LIMIT 200`)
	if err != nil {
		s.salah(w, err)
		return
	}
	type baris struct {
		Waktu      time.Time `json:"waktu"`
		Superadmin string    `json:"superadmin"`
		Aksi       string    `json:"aksi"`
		Detail     string    `json:"detail"`
		IP         string    `json:"ip"`
	}
	daftar, err := pgx.CollectRows(rows, pgx.RowToStructByPos[baris])
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"audit": daftar})
}
