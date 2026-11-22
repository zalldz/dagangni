# Dagangni

Kasir warung yang gampang, untuk banyak toko sekaligus. Jalan di HP lewat browser (bisa dipasang ke layar utama), tetap bisa jualan saat internet mati.

- **Kasir**: ketuk produk → bayar (tunai dengan kembalian, QRIS dengan nominal otomatis, transfer) → struk (cetak / printer Bluetooth via RawBT).
- **Pelanggan**: scan QR di meja atau buka link pesan antar, pesan dari HP sendiri, pantau status.
- **Pemilik**: laporan & grafik, shift kasir dan koreksinya, catatan uang, kelola produk/kasir, unduh Excel, riwayat perubahan.
- **Telegram**: rekap tiap malam, kabar pesanan & keamanan, catat uang lewat chat, reset PIN lupa.

## Susunan
| | |
|---|---|
| `backend/` | Go: API + tampilan dibundel jadi satu program (`backend/dagangni`) |
| `frontend/` | SvelteKit (SPA, PWA offline) → hasil build masuk `backend/web/dist` |
| `docker-compose.yml` | PostgreSQL 16 di `127.0.0.1:5433` |
| `deploy/` | `jalan.sh` (dipakai PM2), `backup.sh` (cron 02.30, simpan 14 hari di `backup/`) |
| `alat/ekspor_laporin.py` | pindah data dari laporin |
| `uji/e2e.py` | uji alur lengkap di browser ukuran HP |

Rencana, status, dan perintah pengembangan: [RENCANA.md](RENCANA.md).

## Menjalankan
```
docker compose up -d                       # database (password di .env: DB_PASSWORD)
cd frontend && npm install && npm run build
cd ../backend && GOTOOLCHAIN=local go build -ldflags="-s -w" -o dagangni .
pm2 start deploy/jalan.sh --name dagangni --interpreter bash && pm2 save
```
Pengaturan lewat `.env`: `DB_PASSWORD` (wajib), `TELEGRAM_TOKEN` (opsional, bot dari @BotFather), `COOKIE_SECURE` (bawaan 1: hanya lewat HTTPS), `PORT` (8099).
Server hanya mendengar di `127.0.0.1`; akses publik lewat Cloudflare Tunnel ke `http://127.0.0.1:8099`.

## Setelah mengubah kode
```
cd frontend && npm run check && npm run build && cd ../backend && go vet ./... && \
  TEST_DATABASE_URL=postgres://dagangni:<DB_PASSWORD>@127.0.0.1:5433/dagangni_tes go test ./... && \
  go build -ldflags="-s -w" -o dagangni . && pm2 restart dagangni
```
