package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"dagangni/app"
	"dagangni/web"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.Error("DATABASE_URL tidak valid", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := app.Migrasi(ctx, db); err != nil {
		slog.Error("migrasi gagal", "err", err)
		os.Exit(1)
	}

	// dagangni superadmin <nama>: buat akun superadmin / siapkan ulang (HP 2FA hilang). Hanya dari server.
	if len(os.Args) == 3 && os.Args[1] == "superadmin" {
		tok, err := app.BuatSuperadmin(ctx, db, os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, "Gagal:", err)
			os.Exit(1)
		}
		fmt.Printf("Buka dalam 30 menit (sekali pakai):\n%s/super/siapkan?token=%s\n", strings.TrimRight(env("PUBLIK_URL", "https://kasir.zalldcloud.biz.id"), "/"), tok)
		return
	}
	// dagangni impor-laporin <ekspor.json> <kode-toko>: pindahkan data laporin jadi satu toko baru
	if len(os.Args) == 4 && os.Args[1] == "impor-laporin" {
		isi, err := os.ReadFile(os.Args[2])
		if err == nil {
			var r string
			if r, err = app.ImporLaporin(ctx, db, isi, os.Args[3]); err == nil {
				fmt.Println("Berhasil:", r)
				return
			}
		}
		fmt.Fprintln(os.Stderr, "Gagal (tidak ada yang tersimpan):", err)
		os.Exit(1)
	}

	s := &app.Server{DB: db, Sekarang: time.Now, CookieSecure: os.Getenv("COOKIE_SECURE") == "1", Web: web.Handler(), KodeLaporin: os.Getenv("LAPORIN_KODE")}
	go func() { // bersih-bersih tiap jam: sesi & kode yang sudah kedaluwarsa
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			_, _ = db.Exec(ctx, `DELETE FROM sesi WHERE kedaluwarsa < now()`)
			_, _ = db.Exec(ctx, `DELETE FROM telegram_kode WHERE kedaluwarsa < now()`)
			_, _ = db.Exec(ctx, `DELETE FROM login_gagal WHERE reset < now()`)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	if tok := os.Getenv("TELEGRAM_TOKEN"); tok != "" {
		s.Bot = app.BaruTelegram(tok, s)
		s.Notif = s.Bot.KabariToko
		go s.Bot.Jalan(ctx)
	}
	// loopback: akses publik hanya lewat tunnel HTTPS (cloudflared)
	addr := net.JoinHostPort(env("HOST", "127.0.0.1"), env("PORT", "8099"))
	srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(c) // selesaikan request yang sedang jalan
	}()
	slog.Info("dagangni jalan", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server berhenti", "err", err)
		os.Exit(1)
	}
}
