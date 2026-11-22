-- Setiap baris data milik satu toko (toko_id). Semua query aplikasi wajib menyaring toko_id.
CREATE TABLE toko (
    id          BIGSERIAL PRIMARY KEY,
    kode        TEXT NOT NULL UNIQUE,              -- dipakai saat login, mis. bakso-pakbudi
    nama        TEXT NOT NULL,
    zona        TEXT NOT NULL DEFAULT 'Asia/Jakarta',
    pajak_persen NUMERIC(5,2) NOT NULL DEFAULT 0,
    diskon_maks NUMERIC(5,2) NOT NULL DEFAULT 10,  -- % maks diskon oleh kasir tanpa PIN owner
    dibuat      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE pengguna (
    id        BIGSERIAL PRIMARY KEY,
    toko_id   BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    nama      TEXT NOT NULL,
    pin_hash  TEXT NOT NULL,
    peran     TEXT NOT NULL CHECK (peran IN ('owner', 'kasir')),
    aktif     BOOLEAN NOT NULL DEFAULT true,
    dibuat    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_pengguna_nama ON pengguna (toko_id, lower(nama));

-- sesi di server: bisa dicabut (ganti PIN, nonaktifkan kasir). Yang disimpan hanya hash token.
CREATE TABLE sesi (
    token_hash  BYTEA PRIMARY KEY,
    pengguna_id BIGINT NOT NULL REFERENCES pengguna(id) ON DELETE CASCADE,
    kedaluwarsa TIMESTAMPTZ NOT NULL
);
CREATE INDEX ix_sesi_pengguna ON sesi (pengguna_id);

-- HP yang pernah sukses login sebagai pengguna ini: tidak ikut kunci per-akun (penyerang tidak bisa mengunci owner)
CREATE TABLE perangkat (
    pengguna_id BIGINT NOT NULL REFERENCES pengguna(id) ON DELETE CASCADE,
    hash        BYTEA NOT NULL,
    terakhir    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (pengguna_id, hash)
);

CREATE TABLE login_gagal (
    k      TEXT PRIMARY KEY,           -- ip:<ip> | n:<toko>/<nama> | h:<toko>/<nama>
    n      INT NOT NULL,
    reset  TIMESTAMPTZ NOT NULL
);

CREATE TABLE produk (
    id        BIGSERIAL PRIMARY KEY,
    toko_id   BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    nama      TEXT NOT NULL,
    harga     BIGINT NOT NULL CHECK (harga > 0),
    stok      INT NOT NULL DEFAULT 0,
    kategori  TEXT NOT NULL DEFAULT 'Makanan' CHECK (kategori IN ('Makanan', 'Minuman')),
    aktif     BOOLEAN NOT NULL DEFAULT true,
    gambar    TEXT,
    dihapus   BOOLEAN NOT NULL DEFAULT false   -- riwayat penjualan tetap merujuk produk
);
CREATE UNIQUE INDEX ux_produk_nama ON produk (toko_id, lower(nama)) WHERE NOT dihapus;

CREATE TABLE shift (
    id          BIGSERIAL PRIMARY KEY,
    toko_id     BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    pengguna_id BIGINT NOT NULL REFERENCES pengguna(id),
    buka        TIMESTAMPTZ NOT NULL DEFAULT now(),
    modal       BIGINT NOT NULL DEFAULT 0,
    tutup       TIMESTAMPTZ,
    kas_hitung  BIGINT,
    kas_sistem  BIGINT
);
CREATE UNIQUE INDEX ux_shift_buka ON shift (pengguna_id) WHERE tutup IS NULL;

CREATE TABLE pesanan (
    id          BIGSERIAL PRIMARY KEY,
    toko_id     BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    pengguna_id BIGINT NOT NULL REFERENCES pengguna(id),
    shift_id    BIGINT REFERENCES shift(id),
    waktu       TIMESTAMPTZ NOT NULL DEFAULT now(),
    subtotal    BIGINT NOT NULL,
    diskon      BIGINT NOT NULL DEFAULT 0,
    pajak       BIGINT NOT NULL DEFAULT 0,
    total       BIGINT NOT NULL,
    metode      TEXT NOT NULL CHECK (metode IN ('tunai', 'qris', 'transfer')),
    bayar       BIGINT NOT NULL,
    kembali     BIGINT NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'selesai' CHECK (status IN ('selesai', 'batal')),
    kunci       TEXT,                 -- id unik dari HP: kirim ulang (sinkron offline) tidak dobel
    offline     BOOLEAN NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX ux_pesanan_kunci ON pesanan (toko_id, kunci) WHERE kunci IS NOT NULL;
CREATE INDEX ix_pesanan_waktu ON pesanan (toko_id, waktu);

CREATE TABLE pesanan_item (
    pesanan_id BIGINT NOT NULL REFERENCES pesanan(id) ON DELETE CASCADE,
    produk_id  BIGINT NOT NULL REFERENCES produk(id),
    nama       TEXT NOT NULL,          -- salinan saat dijual: ganti nama/harga tidak mengubah riwayat
    harga      BIGINT NOT NULL,
    qty        INT NOT NULL CHECK (qty > 0)
);
CREATE INDEX ix_item_pesanan ON pesanan_item (pesanan_id);

-- uang masuk/keluar di luar penjualan (belanja bahan, listrik, modal tambahan)
CREATE TABLE kas (
    id        BIGSERIAL PRIMARY KEY,
    toko_id   BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    waktu     TIMESTAMPTZ NOT NULL DEFAULT now(),
    jenis     TEXT NOT NULL CHECK (jenis IN ('masuk', 'keluar')),
    keterangan TEXT NOT NULL,
    jumlah    BIGINT NOT NULL CHECK (jumlah > 0)
);
CREATE INDEX ix_kas_waktu ON kas (toko_id, waktu);

CREATE TABLE audit (
    id        BIGSERIAL PRIMARY KEY,
    toko_id   BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    waktu     TIMESTAMPTZ NOT NULL DEFAULT now(),
    pengguna  TEXT NOT NULL,
    aksi      TEXT NOT NULL,
    detail    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ix_audit_toko ON audit (toko_id, id DESC);
