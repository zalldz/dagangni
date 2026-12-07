# Dagangni

Kasir warung yang gampang, satu layanan untuk banyak toko. Jalan di HP lewat browser (bisa dipasang ke layar utama) dan tetap bisa jualan saat internet mati. Penerus aplikasi lama "laporin".

> 🖥️ **Coba demo langsung (tanpa install)**: [https://zalldz.github.io/dagangni](https://zalldz.github.io/dagangni)
> Simulasi kasir frontend-saja: ketuk produk → bayar → struk. Semua data palsu, hilang saat refresh —
> versi asli (backend + database) pasang sendiri dengan panduan di bawah.

## Fitur
- **Kasir**: ketuk produk → bayar (tunai dengan kembalian, QRIS dengan nominal otomatis, transfer) → struk (cetak browser, atau printer Bluetooth lewat RawBT). Diskon dan pajak.
- **Pelanggan**: scan QR meja atau buka link pesan antar, pesan dari HP sendiri, pantau status.
- **Pemilik**: laporan dan grafik, shift kasir dan koreksinya, catatan uang, kelola produk dan kasir, ekspor CSV, riwayat perubahan.
- **Superadmin**: kelola toko dan pengguna, wajib 2FA.
- **Telegram** (opsional): rekap, kabar pesanan dan keamanan, catat uang lewat chat, reset PIN.

## Teknologi
Go (`net/http`, pgx), PostgreSQL 16, SvelteKit (SPA/PWA). Tampilan dibundel ke dalam satu binary Go.

| Folder / file | Isi |
|---|---|
| `backend/` | API dan migrasi database (`app/skema/`) |
| `frontend/` | tampilan; hasil build masuk ke `backend/web/dist` |
| `docker-compose.yml` | PostgreSQL di `127.0.0.1:5433` |
| `deploy/jalan.sh` | menjalankan binary dengan isi `.env` (dipakai PM2) |
| `deploy/backup.sh` | dump database, disimpan 14 hari di `backup/` |
| `alat/ekspor_laporin.py` | ekspor data laporin |
| `uji/e2e.py` | uji alur lengkap di browser ukuran HP |
| `RENCANA.md` | keputusan desain dan status tahapan |

## Pasang dari nol
Butuh: Go 1.22+, Node.js 22, Docker + Compose, PM2.

```bash
git clone git@github.com:zalldz/dagangni.git && cd dagangni
# atau: gh repo clone zalldz/dagangni

# 1. rahasia (file .env tidak ikut git)
printf 'DB_PASSWORD=%s\n' "$(openssl rand -hex 24)" > .env && chmod 600 .env

# 2. database
docker compose up -d

# 3. build: frontend DULU, baru backend (tampilan ikut dibundel)
(cd frontend && npm ci && npm run build)
(cd backend && GOTOOLCHAIN=local go build -ldflags="-s -w" -o dagangni .)

# 4. jalankan (skema database dibuat otomatis)
pm2 start deploy/jalan.sh --name dagangni --interpreter bash && pm2 save
```

Buka `http://127.0.0.1:8099`, lalu **Buat toko**. Kamu dapat kode toko; kasir masuk dengan kode toko + nama + PIN.

Untuk mencoba lewat `http://` tanpa HTTPS, tambahkan `COOKIE_SECURE=0` di `.env`, kalau tidak login tidak akan tersimpan.

## Pengaturan (`.env`)
| Variabel | Bawaan | Keterangan |
|---|---|---|
| `DB_PASSWORD` | — | **wajib**; hanya huruf/angka (dipakai di dalam URL database) |
| `PORT` | `8099` | port aplikasi |
| `HOST` | `127.0.0.1` | alamat yang didengarkan |
| `COOKIE_SECURE` | `1` | `1` = cookie hanya lewat HTTPS |
| `TELEGRAM_TOKEN` | kosong | token bot dari @BotFather; kosong = bot mati |
| `PUBLIK_URL` | `https://kasir.example.com` | alamat publik untuk link penyiapan superadmin; ganti kalau domainmu lain |
| `LAPORIN_KODE` | kosong | kode toko hasil impor; alamat lama `/pos/...` dialihkan ke toko itu |

`jalan.sh` menyusun `DATABASE_URL` sendiri dari `DB_PASSWORD`.

**Akses publik**: aplikasi hanya mendengar di `127.0.0.1`. Pasang HTTPS di depannya, misalnya Cloudflare Tunnel ke `http://127.0.0.1:<PORT>`.

## Superadmin
Hanya bisa dibuat dari server:

```bash
set -a; source .env; set +a
DATABASE_URL="postgres://dagangni:$DB_PASSWORD@127.0.0.1:5433/dagangni" backend/dagangni superadmin <nama>
```

Perintah ini mencetak link sekali pakai (30 menit) untuk membuat akses dan 2FA. Jalankan lagi kalau HP 2FA hilang.

## Bot Telegram
Hubungkan dari aplikasi: **Kelola → Toko → Hubungkan Telegram**.

| Kirim | Hasil |
|---|---|
| `rekap` / `rekap minggu` | ringkasan hari ini / 7 hari |
| `produk` | daftar harga dan stok |
| `produk kopi 15000 50` | tambah/ubah produk (harga, stok) |
| `stok kopi +20` | tambah stok (`stok kopi 20` = jadi 20) |
| `beli gula 50rb` | catat uang keluar |
| `terima titipan 100rb` | catat uang masuk |
| `/pin 123456` | ganti PIN pemilik |
| `/kasir` | kode toko |

Otomatis: rekap 20.00, rekap mingguan Senin 07.00, stok menipis 08.00.

## Backup dan pulihkan
```bash
mkdir -p backup && deploy/backup.sh
# cron harian 02.30 (ganti /path/ke):
# 30 2 * * * /path/ke/dagangni/deploy/backup.sh >> /path/ke/dagangni/backup/backup.log 2>&1

# pulihkan ke database kosong
gunzip -c backup/dagangni-YYYYMMDD.sql.gz | docker exec -i dagangni-db psql -U dagangni -d <db-kosong>
```

## Pengembangan
```bash
set -a; source .env; set +a
URL="postgres://dagangni:$DB_PASSWORD@127.0.0.1:5433"

# PORT dan token dipaksa supaya tidak bentrok dengan layanan/bot yang sedang jalan
(cd backend && PORT=8099 TELEGRAM_TOKEN= COOKIE_SECURE=0 DATABASE_URL="$URL/dagangni" GOTOOLCHAIN=local go run .)
(cd frontend && npm run dev)                            # tampilan, /api diteruskan ke :8099
```

Tes memakai database terpisah. **Skemanya dihapus setiap kali tes jalan**, jadi jangan pernah arahkan `TEST_DATABASE_URL` ke database asli.

```bash
docker exec dagangni-db createdb -U dagangni dagangni_tes   # sekali saja
(cd backend && TEST_DATABASE_URL="$URL/dagangni_tes" go test ./...)
(cd frontend && npm run check)
```

Uji alur di browser (butuh Playwright untuk Python; backend di `:8099` dengan database kosong): `python3 uji/e2e.py <folder-screenshot>`.

## Setelah mengubah kode
```bash
(cd frontend && npm run check && npm run build) && \
(cd backend && go vet ./... && GOTOOLCHAIN=local go build -ldflags="-s -w" -o dagangni .) && \
pm2 restart dagangni
```

## Pindah dari laporin
`laporin.db` hanya dibaca. File JSON hasil ekspor berisi hash PIN dan data pelanggan, jadi hapus setelah impor.

```bash
(umask 077; python3 -I alat/ekspor_laporin.py /path/laporin.db > /tmp/l.json)
set -a; source .env; set +a
DATABASE_URL="postgres://dagangni:$DB_PASSWORD@127.0.0.1:5433/dagangni" \
  backend/dagangni impor-laporin /tmp/l.json <kode-toko-baru> && rm /tmp/l.json
```
