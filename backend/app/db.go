package app

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed skema/*.sql
var skemaFS embed.FS

// Migrasi menjalankan file skema/NNN_*.sql yang belum pernah dijalankan, berurutan, masing-masing dalam satu transaksi.
func Migrasi(ctx context.Context, db *pgxpool.Pool) error {
	if _, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS skema_versi (nama TEXT PRIMARY KEY, waktu TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	nama, err := fs.Glob(skemaFS, "skema/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(nama)
	for _, n := range nama {
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			// kunci: dua proses yang start bersamaan tidak menjalankan migrasi dua kali
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(4242)`); err != nil {
				return err
			}
			var ada bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM skema_versi WHERE nama=$1)`, n).Scan(&ada); err != nil || ada {
				return err
			}
			sql, err := skemaFS.ReadFile(n)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("%s: %w", n, err)
			}
			_, err = tx.Exec(ctx, `INSERT INTO skema_versi (nama) VALUES ($1)`, n)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Gagal = kesalahan yang aman ditampilkan ke pengguna (input salah, stok kurang, dst) → HTTP 400.
type Gagal struct{ Pesan string }

func (g Gagal) Error() string { return g.Pesan }

func gagal(format string, a ...any) error { return Gagal{fmt.Sprintf(format, a...)} }

func isGagal(err error) (Gagal, bool) {
	var g Gagal
	ok := errors.As(err, &g)
	return g, ok
}
