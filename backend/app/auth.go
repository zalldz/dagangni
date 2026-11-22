package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

const (
	umurSesi    = 12 * time.Hour // sesi habis bila tidak dipakai 12 jam
	cookieDev   = "dg_dev"
	pesanKunci  = "Terlalu banyak percobaan. Coba lagi nanti, atau login dari HP yang biasa dipakai."
	batasIP     = 5  // per 5 menit
	batasNama   = 10 // per 5 menit
	batasHarian = 20 // per 24 jam: tanpa ini 10/5 menit = 2.880 tebakan/hari dari internet
	batasDaftar = 5  // toko baru per IP per 24 jam
)

var (
	rePinOwner   = regexp.MustCompile(`^\d{6,8}$`)
	rePinKasir   = regexp.MustCompile(`^\d{4,8}$`)
	reBukanHuruf = regexp.MustCompile(`[^a-z0-9]+`)
	hashPalsu, _ = bcrypt.GenerateFromPassword([]byte("pin-palsu-000000"), bcrypt.DefaultCost)
)

func cekPin(pin, peran string) error {
	if peran == "owner" && !rePinOwner.MatchString(pin) {
		return gagal("PIN pemilik harus 6-8 angka")
	}
	if !rePinKasir.MatchString(pin) {
		return gagal("PIN harus 4-8 angka")
	}
	return nil
}

func cekNama(nama, apa string, maks int) (string, error) {
	nama = strings.TrimSpace(nama)
	if n := utf8.RuneCountInString(nama); n < 1 || n > maks {
		return "", gagal("%s 1-%d huruf", apa, maks)
	}
	return nama, nil
}

func acak(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // sumber acak OS rusak: lebih aman berhenti
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

// ---------- kunci salah PIN (di DB: tetap terkunci walau server restart) ----------

func (s *Server) terkunci(ctx context.Context, batas map[string]int) (bool, error) {
	for k, maks := range batas {
		var n int
		err := s.DB.QueryRow(ctx, `SELECT n FROM login_gagal WHERE k=$1 AND reset > $2`, k, s.Sekarang()).Scan(&n)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
		if n >= maks {
			return true, nil
		}
	}
	return false, nil
}

// catatGagal menambah hitungan; jendela tetap dari gagal pertama (tidak diperpanjang). Kunci "h:" berjendela 24 jam.
func (s *Server) catatGagal(ctx context.Context, kunci ...string) (map[string]int, error) {
	now := s.Sekarang()
	if _, err := s.DB.Exec(ctx, `DELETE FROM login_gagal WHERE reset <= $1`, now); err != nil {
		return nil, err
	}
	hasil := map[string]int{}
	for _, k := range kunci {
		jendela := 5 * time.Minute
		if strings.HasPrefix(k, "h:") || strings.HasPrefix(k, "d:") {
			jendela = 24 * time.Hour
		}
		var n int
		err := s.DB.QueryRow(ctx, `INSERT INTO login_gagal (k, n, reset) VALUES ($1, 1, $2)
			ON CONFLICT (k) DO UPDATE SET n = login_gagal.n + 1 RETURNING n`, k, now.Add(jendela)).Scan(&n)
		if err != nil {
			return nil, err
		}
		hasil[k] = n
	}
	return hasil, nil
}

// ---------- sesi ----------

func (s *Server) buatSesi(ctx context.Context, w http.ResponseWriter, r *http.Request, penggunaID int64) error {
	tok := acak(32)
	if _, err := s.DB.Exec(ctx, `INSERT INTO sesi (token_hash, pengguna_id, kedaluwarsa) VALUES ($1,$2,$3)`,
		hash(tok), penggunaID, s.Sekarang().Add(umurSesi)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: namaCookie, Value: tok, Path: "/", MaxAge: 30 * 86400,
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode})
	// tandai HP ini sebagai perangkat dikenal untuk pengguna ini
	dev := ""
	if c, err := r.Cookie(cookieDev); err == nil && len(c.Value) >= 20 {
		dev = c.Value
	} else {
		dev = acak(24)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieDev, Value: dev, Path: "/", MaxAge: 365 * 86400,
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode})
	_, err := s.DB.Exec(ctx, `INSERT INTO perangkat (pengguna_id, hash) VALUES ($1,$2)
		ON CONFLICT (pengguna_id, hash) DO UPDATE SET terakhir = now()`, penggunaID, hash(dev))
	return err
}

func (s *Server) perangkatDikenal(ctx context.Context, r *http.Request, penggunaID int64) bool {
	c, err := r.Cookie(cookieDev)
	if err != nil || penggunaID == 0 {
		return false
	}
	var ada bool
	_ = s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM perangkat WHERE pengguna_id=$1 AND hash=$2)`, penggunaID, hash(c.Value)).Scan(&ada)
	return ada
}

// ---------- handler ----------

// daftar: toko baru + akun pemilik, langsung login.
func (s *Server) daftar(w http.ResponseWriter, r *http.Request) {
	var d struct {
		NamaToko string `json:"nama_toko"`
		Nama     string `json:"nama"`
		Pin      string `json:"pin"`
	}
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	ctx := r.Context()
	kIP := "d:" + ipKlien(r)
	if kunci, err := s.terkunci(ctx, map[string]int{kIP: batasDaftar}); err != nil || kunci {
		if err != nil {
			s.salah(w, err)
		} else {
			tulis(w, 429, map[string]string{"error": "Terlalu banyak pendaftaran dari jaringan ini, coba besok"})
		}
		return
	}
	namaToko, err := cekNama(d.NamaToko, "Nama toko", 40)
	if err == nil {
		d.Nama, err = cekNama(d.Nama, "Nama", 30)
	}
	if err == nil {
		err = cekPin(d.Pin, "owner")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	ph, err := bcrypt.GenerateFromPassword([]byte(d.Pin), bcrypt.DefaultCost)
	if err != nil {
		s.salah(w, err)
		return
	}
	dasar := strings.Trim(reBukanHuruf.ReplaceAllString(strings.ToLower(namaToko), "-"), "-")
	if len(dasar) < 3 {
		dasar = "toko"
	}
	if len(dasar) > 24 {
		dasar = strings.TrimRight(dasar[:24], "-")
	}
	var kode string
	var uid int64
	for i := 1; ; i++ {
		kode = dasar
		if i > 1 {
			kode = fmt.Sprintf("%s-%d", dasar, i)
		}
		err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			var tid int64
			if err := tx.QueryRow(ctx, `INSERT INTO toko (kode, nama) VALUES ($1,$2) RETURNING id`, kode, namaToko).Scan(&tid); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `INSERT INTO pengguna (toko_id, nama, pin_hash, peran) VALUES ($1,$2,$3,'owner') RETURNING id`,
				tid, d.Nama, string(ph)).Scan(&uid)
		})
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" && i < 50 { // kode toko sudah dipakai: coba akhiran berikutnya
			continue
		}
		break
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	if _, err := s.catatGagal(ctx, kIP); err != nil { // hitung pendaftaran per IP (bukan gagal, tapi pakai pembatas yang sama)
		s.salah(w, err)
		return
	}
	if err := s.buatSesi(ctx, w, r, uid); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]string{"kode_toko": kode})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var d struct {
		KodeToko string `json:"kode_toko"`
		Nama     string `json:"nama"`
		Pin      string `json:"pin"`
	}
	if err := baca(r, &d); err != nil {
		s.salah(w, err)
		return
	}
	ctx := r.Context()
	kode := strings.ToLower(strings.TrimSpace(d.KodeToko))
	nama := strings.TrimSpace(d.Nama)
	akun := kode + "/" + strings.ToLower(nama)
	if len(akun) > 80 {
		akun = akun[:80]
	}
	kIP, kN, kH := "ip:"+ipKlien(r), "n:"+akun, "h:"+akun

	var u struct {
		ID, TokoID  int64
		Hash, Peran string
	}
	err := s.DB.QueryRow(ctx, `SELECT u.id, u.toko_id, u.pin_hash, u.peran FROM pengguna u JOIN toko t ON t.id=u.toko_id
		WHERE t.kode=$1 AND lower(u.nama)=lower($2) AND u.aktif AND t.aktif`, kode, nama).Scan(&u.ID, &u.TokoID, &u.Hash, &u.Peran)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.salah(w, err)
		return
	}
	dikenal := s.perangkatDikenal(ctx, r, u.ID)
	batas := map[string]int{kIP: batasIP}
	if !dikenal { // HP yang biasa dipakai tidak ikut kunci per-akun: penyerang tidak bisa mengunci pemilik keluar
		batas[kN], batas[kH] = batasNama, batasHarian
	}
	if kunci, err := s.terkunci(ctx, batas); err != nil || kunci {
		if err != nil {
			s.salah(w, err)
		} else {
			tulis(w, 429, map[string]string{"error": pesanKunci})
		}
		return
	}
	// akun tak ada tetap menghitung bcrypt: waktu respons sama, nama tidak bisa ditebak lewat timing
	h := u.Hash
	if u.ID == 0 {
		h = string(hashPalsu)
	}
	cocok, lama := cocokPin(h, d.Pin)
	if !cocok || u.ID == 0 {
		n, err := s.catatGagal(ctx, kIP, kN, kH)
		if err != nil {
			s.salah(w, err)
			return
		}
		if s.Notif != nil && u.ID != 0 && (n[kH] == batasNama || n[kH] == batasHarian) { // maks 2 kabar per akun per hari
			pesan := fmt.Sprintf("🚨 %dx PIN salah untuk akun '%s' dalam 24 jam (terakhir dari IP %s). ", n[kH], nama, ipKlien(r))
			if n[kH] >= batasHarian {
				pesan += "Login dari HP baru dikunci 24 jam. "
			}
			s.Notif(u.TokoID, pesan+"Bukan Anda? Segera ganti PIN.")
		}
		tulis(w, 401, map[string]string{"error": "Nama atau PIN salah"})
		return
	}
	if _, err := s.DB.Exec(ctx, `DELETE FROM login_gagal WHERE k=$1`, kIP); err != nil {
		s.salah(w, err)
		return
	}
	if lama { // hash dari laporin: ganti ke bcrypt sekarang selagi PIN asli diketahui
		if nh, err := bcrypt.GenerateFromPassword([]byte(d.Pin), bcrypt.DefaultCost); err == nil {
			_, _ = s.DB.Exec(ctx, `UPDATE pengguna SET pin_hash=$2 WHERE id=$1`, u.ID, string(nh))
		}
	}
	if u.Peran == "owner" && !dikenal && s.Notif != nil {
		s.Notif(u.TokoID, fmt.Sprintf("🔐 Login pemilik '%s' dari HP baru (IP %s). Bukan Anda? Segera ganti PIN.", nama, ipKlien(r)))
	}
	if err := s.buatSesi(ctx, w, r, u.ID); err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(namaCookie); err == nil {
		if _, err := s.DB.Exec(r.Context(), `DELETE FROM sesi WHERE token_hash=$1`, hash(c.Value)); err != nil {
			s.salah(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: namaCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode})
	tulis(w, 200, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	p := penggunaDari(r)
	sh, err := s.shiftAktif(r.Context(), p.ID)
	if err != nil {
		s.salah(w, err)
		return
	}
	t, err := s.ambilToko(r.Context(), p.TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"pengguna": p, "shift": sh, "toko": t})
}

// cekPinPemilik: persetujuan pemilik di HP kasir (diskon di atas batas). Ikut batas salah PIN seperti login.
func (s *Server) cekPinPemilik(r *http.Request, p Pengguna, pin string) (string, error) {
	ctx := r.Context()
	akun := p.KodeToko + "/#pin-pemilik"
	kIP, kN, kH := "ip:"+ipKlien(r), "n:"+akun, "h:"+akun
	if kunci, err := s.terkunci(ctx, map[string]int{kIP: batasIP, kN: batasNama, kH: batasHarian}); err != nil || kunci {
		if err != nil {
			return "", err
		}
		return "", gagal("Terlalu banyak PIN pemilik salah, coba lagi nanti")
	}
	rows, err := s.DB.Query(ctx, `SELECT nama, pin_hash FROM pengguna WHERE toko_id=$1 AND peran='owner' AND aktif`, p.TokoID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var nama, h string
		if err := rows.Scan(&nama, &h); err != nil {
			return "", err
		}
		if ok, _ := cocokPin(h, pin); ok {
			return nama, nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if _, err := s.catatGagal(ctx, kIP, kN, kH); err != nil {
		return "", err
	}
	return "", gagal("PIN pemilik salah")
}

// ---------- kelola kasir (pemilik) ----------

func (s *Server) kasirDaftar(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT id, nama, peran, aktif FROM pengguna WHERE toko_id=$1 ORDER BY peran DESC, lower(nama)`, penggunaDari(r).TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	type baris struct {
		ID    int64  `json:"id"`
		Nama  string `json:"nama"`
		Peran string `json:"peran"`
		Aktif bool   `json:"aktif"`
	}
	daftar, err := pgx.CollectRows(rows, pgx.RowToStructByPos[baris])
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]any{"kasir": daftar})
}

func (s *Server) kasirBaru(w http.ResponseWriter, r *http.Request) {
	var d struct{ Nama, Pin string }
	err := baca(r, &d)
	if err == nil {
		d.Nama, err = cekNama(d.Nama, "Nama kasir", 30)
	}
	if err == nil {
		err = cekPin(d.Pin, "kasir")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	ph, err := bcrypt.GenerateFromPassword([]byte(d.Pin), bcrypt.DefaultCost)
	if err != nil {
		s.salah(w, err)
		return
	}
	p := penggunaDari(r)
	ctx := r.Context()
	var id int64
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO pengguna (toko_id, nama, pin_hash, peran) VALUES ($1,$2,$3,'kasir') RETURNING id`,
			p.TokoID, d.Nama, string(ph)).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, p, "kasir", "tambah "+d.Nama)
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		err = gagal("Nama sudah dipakai di toko ini")
	}
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]int64{"id": id})
}

// kasirUbah: {"pin": "..."} dan/atau {"aktif": bool}. Ganti PIN / nonaktifkan = semua sesi orang itu keluar.
func (s *Server) kasirUbah(w http.ResponseWriter, r *http.Request) {
	id, err := idPath(r)
	var d struct {
		Pin   *string
		Aktif *bool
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
		var nama, peran string
		if err := tx.QueryRow(ctx, `SELECT nama, peran FROM pengguna WHERE id=$1 AND toko_id=$2 FOR UPDATE`, id, p.TokoID).Scan(&nama, &peran); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return gagal("Kasir tidak ada")
			}
			return err
		}
		if d.Pin != nil {
			if err := cekPin(*d.Pin, peran); err != nil {
				return err
			}
			ph, err := bcrypt.GenerateFromPassword([]byte(*d.Pin), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE pengguna SET pin_hash=$2 WHERE id=$1`, id, string(ph)); err != nil {
				return err
			}
			if err := audit(ctx, tx, p, "kasir", "ganti PIN "+nama); err != nil {
				return err
			}
		}
		if d.Aktif != nil {
			if !*d.Aktif && peran == "owner" {
				return gagal("Pemilik tidak bisa dinonaktifkan")
			}
			if _, err := tx.Exec(ctx, `UPDATE pengguna SET aktif=$2 WHERE id=$1`, id, *d.Aktif); err != nil {
				return err
			}
			if err := audit(ctx, tx, p, "kasir", fmt.Sprintf("%s aktif=%v", nama, *d.Aktif)); err != nil {
				return err
			}
		}
		if d.Pin != nil || (d.Aktif != nil && !*d.Aktif) {
			_, err := tx.Exec(ctx, `DELETE FROM sesi WHERE pengguna_id=$1`, id)
			return err
		}
		return nil
	})
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]bool{"ok": true})
}
