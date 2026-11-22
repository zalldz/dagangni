-- Superadmin: pengelola layanan (semua toko). Terpisah dari akun toko; wajib password + 2FA (TOTP).
CREATE TABLE superadmin (
    id          BIGSERIAL PRIMARY KEY,
    nama        TEXT NOT NULL UNIQUE,
    pass_hash   TEXT,                    -- NULL sampai penyiapan selesai
    totp_rahasia TEXT,                   -- base32; NULL sampai penyiapan selesai
    totp_akhir  BIGINT NOT NULL DEFAULT 0, -- langkah waktu kode terakhir yang dipakai: kode yang sama tidak bisa dipakai ulang
    siap_token  BYTEA,                   -- hash token penyiapan sekali pakai (dibuat dari server)
    siap_sampai TIMESTAMPTZ,
    aktif       BOOLEAN NOT NULL DEFAULT true,
    dibuat      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sesi_super (
    token_hash    BYTEA PRIMARY KEY,
    superadmin_id BIGINT NOT NULL REFERENCES superadmin(id) ON DELETE CASCADE,
    kedaluwarsa   TIMESTAMPTZ NOT NULL,   -- geser: 30 menit tanpa aktivitas
    mutlak        TIMESTAMPTZ NOT NULL    -- batas keras: 8 jam sejak masuk
);

CREATE TABLE audit_super (
    id        BIGSERIAL PRIMARY KEY,
    waktu     TIMESTAMPTZ NOT NULL DEFAULT now(),
    superadmin TEXT NOT NULL,
    aksi      TEXT NOT NULL,
    detail    TEXT NOT NULL DEFAULT '',
    ip        TEXT NOT NULL DEFAULT ''
);

-- toko yang dibekukan superadmin: tidak bisa login / dipakai, data tetap ada
ALTER TABLE toko ADD COLUMN aktif BOOLEAN NOT NULL DEFAULT true;
