# Dagangni — rencana

Aplikasi kasir untuk warung, satu layanan untuk banyak toko. Penerus laporin (Python), setara fitur penuh.
Pegangan utama: **dipakai orang awam** — ringan, langsung jalan, tanpa aturan tersembunyi, tetap jualan saat internet mati.

## Arsitektur

| Lapisan | Pilihan | Alasan singkat |
|---|---|---|
| Backend | Go (stdlib `net/http`, pgx) | satu binary, RAM kecil, sederhana dirawat |
| Database | PostgreSQL 16 | banyak toko, data tiap toko terpisah (`toko_id` di setiap tabel) |
| Frontend | SvelteKit (TypeScript) → PWA, nanti Capacitor (APK) | ringan di HP murah, offline, printer Bluetooth |
| Offline | transaksi disimpan di HP (IndexedDB) + kunci idempoten → sinkron | kasir tidak macet saat sinyal hilang |

Uang selalu `BIGINT` rupiah (tanpa desimal). Waktu `timestamptz`, ditampilkan sesuai zona toko (WIB/WITA/WIT).

## Login (orang awam)
- Daftar toko: nama toko, nama pemilik, PIN 6 angka → dapat **kode toko** (mis. `bakso-pakbudi`).
- Login: kode toko + nama + PIN. HP mengingat kode toko, jadi kasir cukup pilih nama + PIN.
- Sesi disimpan di server (bisa dicabut), cookie HttpOnly/Secure/SameSite.
- Batas salah PIN: per IP 5/5 menit, per akun 10/5 menit dan 20/24 jam; HP yang pernah login dikecualikan (anti-kunci-paksa). Notif Telegram saat ada tebakan.

## Tahap
1. ✅ **Fondasi backend** (2026-11-22) — skema DB multi-toko, daftar toko, login/sesi, produk + kategori + stok, checkout idempoten, riwayat, batal. Tes integrasi ke Postgres sungguhan, termasuk tes isolasi antar toko.
2. ✅ **Uang & laporan** (2026-11-22) — shift (modal, kas sistem, koreksi), catatan uang manual, laporan harian/rentang, audit log, ekspor CSV, diskon + batas diskon kasir + persetujuan PIN owner, pajak.
3. ✅ **Frontend kasir** (2026-11-22) — SvelteKit PWA: kasir, riwayat, admin; offline-first + antrean sinkron.
4. ✅ **Pembayaran & struk** (2026-11-22) — QRIS dinamis dari QRIS statis toko, struk teks/ESC-POS, printer LAN, RawBT/Bluetooth.
5. ✅ **Pelanggan** (2026-11-22) — menu QR per meja, pesan antar (status, ongkir, QR pembayaran), foto produk.
6. ✅ **Telegram** (2026-11-22) — bot per toko: catat uang, rekap harian/mingguan + grafik, stok menipis, backup, notif keamanan.
7. ✅ **Pindah dari laporin** (2026-11-22: data JAJANAN MAMA ALI sudah diimpor, angka cocok; laporin masih jalan sampai pemilik memutuskan) — skrip impor `laporin.db` ke satu toko, uji paralel, lalu matikan laporin.
8. ✅ **Produksi** (2026-11-22 13.58 WIB: Dagangni MENGGANTIKAN laporin di https://kasir.zalldcloud.biz.id — PM2 `dagangni` port 8098, bot @LaporCuk_bot, alamat lama /pos/... dialihkan; laporin dihentikan (pm2 stop). Backup cron 02.30 teruji pulih) — deploy (systemd/PM2 + cloudflared), backup Postgres terjadwal, pemantauan.

## Paritas fitur laporin (centang saat selesai)
- [x] login PIN owner/kasir, ganti PIN = semua sesi keluar, nonaktifkan kasir (+ daftar toko, kunci salah PIN, isolasi toko)
- [x] produk: tambah/ubah/hapus, aktif/nonaktif, stok ±, kategori, foto (dikecilkan di HP, disimpan di DB) — aktif/nonaktif massal sengaja tidak dibuat: tiap produk punya sakelar sendiri
- [x] kasir: keranjang, diskon %/Rp, pajak, tunai (kembalian)/QRIS/transfer, kunci idempoten, offline (+ persetujuan diskon PIN pemilik, pengaturan pajak/zona, buka aplikasi tanpa internet)
- [x] riwayat hari ini, batal order (stok kembali), koreksi metode bayar
- [x] shift: buka (modal), tutup (kas dihitung), rincian modal + tunai − pengeluaran, koreksi (pengeluaran hanya mengurangi laci pencatatnya)
- [x] laporan 1/7/30 hari, per metode, per kasir, terlaris, stok menipis, pengeluaran (+ per hari, rentang tanggal, zona toko)
- [x] catatan uang manual + hapus, audit log
- [x] ekspor CSV (order & item) — unduh backup .db diganti backup Postgres terjadwal di server (tahap 8), karena satu DB berisi banyak toko
- [x] QRIS dinamis (sama persis dengan laporin), baca foto QRIS statis, QR langsung di lembar Bayar
- [x] struk (cetak browser, RawBT untuk printer Bluetooth/LAN) — cetak LAN langsung dari server dihapus: server SaaS tidak berada di jaringan warung
- [x] menu QR meja + cetak QR meja, pesan antar + status + ongkir (+ QRIS dinamis di HP pelanggan, rem spam per IP & per toko)
- [x] bot Telegram: catat masuk/keluar, rekap 20:00, mingguan Senin (+ grafik batang teks & file CSV), stok menipis, produk/stok, /pin (reset PIN lupa), /kasir — satu bot untuk semua toko, dihubungkan dengan kode sekali pakai
- [x] notif keamanan: login owner perangkat baru, rekening/QRIS diubah, tebakan PIN (+ pesanan pelanggan baru)

## Menjalankan (pengembang)
```
docker compose up -d                      # Postgres di 127.0.0.1:5433 (password di .env)
cd backend
DATABASE_URL=postgres://dagangni:<DB_PASSWORD>@127.0.0.1:5433/dagangni go run .        # http://127.0.0.1:8099
TEST_DATABASE_URL=postgres://dagangni:<DB_PASSWORD>@127.0.0.1:5433/dagangni_tes go test ./...
cd ../frontend && npm install && npm run build   # hasil ke backend/web/dist, ikut dibundel saat go build
npm run dev                                      # pengembangan tampilan, /api diteruskan ke :8099
python3 uji/e2e.py <folder>                      # uji alur lengkap di browser ukuran HP (DB kosong)

# pindah dari laporin (laporin.db dibuka read-only; hapus file JSON setelahnya: berisi hash PIN & data pelanggan)
python3 -I alat/ekspor_laporin.py /path/laporin.db > /tmp/l.json && chmod 600 /tmp/l.json
DATABASE_URL=... backend/dagangni impor-laporin /tmp/l.json <kode-toko> && rm /tmp/l.json
```
Go 1.22 di server ini: pakai `GOTOOLCHAIN=local`; dependensi dipatok ke versi yang cocok (pgx v5.7.2, x/crypto v0.31.0).
