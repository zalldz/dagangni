-- struk & pembayaran
ALTER TABLE toko ADD COLUMN alamat TEXT NOT NULL DEFAULT '';
ALTER TABLE toko ADD COLUMN footer TEXT NOT NULL DEFAULT 'Terima kasih!';
ALTER TABLE toko ADD COLUMN lebar_struk INT NOT NULL DEFAULT 32 CHECK (lebar_struk IN (32, 48)); -- 58mm / 80mm
ALTER TABLE toko ADD COLUMN qris_statis TEXT NOT NULL DEFAULT '';
ALTER TABLE toko ADD COLUMN rekening TEXT NOT NULL DEFAULT '';
-- pesanan pelanggan
ALTER TABLE toko ADD COLUMN antar_aktif BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE toko ADD COLUMN ongkir BIGINT NOT NULL DEFAULT 0 CHECK (ongkir >= 0);
ALTER TABLE toko ADD COLUMN meja_aktif BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE pesanan ADD COLUMN ongkir BIGINT NOT NULL DEFAULT 0;

-- foto produk di DB: ikut backup, tidak ada folder file yang terpisah. Sudah dikecilkan di HP (maks ~300KB).
CREATE TABLE produk_foto (
    produk_id BIGINT PRIMARY KEY REFERENCES produk(id) ON DELETE CASCADE,
    tipe      TEXT NOT NULL,
    data      BYTEA NOT NULL
);

-- pesanan dari pelanggan (scan QR meja / link pesan antar), diproses kasir lalu jadi transaksi
CREATE TABLE pesanan_masuk (
    id         BIGSERIAL PRIMARY KEY,
    toko_id    BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    kode       TEXT NOT NULL UNIQUE,          -- dilihat pelanggan untuk cek status; acak, tidak bisa ditebak
    waktu      TIMESTAMPTZ NOT NULL DEFAULT now(),
    meja       INT,                            -- NULL = pesan antar
    nama       TEXT NOT NULL,
    hp         TEXT NOT NULL DEFAULT '',
    alamat     TEXT NOT NULL DEFAULT '',
    catatan    TEXT NOT NULL DEFAULT '',
    items      JSONB NOT NULL,                 -- [{id, nama, harga, qty}] salinan saat dipesan
    ongkir     BIGINT NOT NULL DEFAULT 0,
    bayar      TEXT NOT NULL DEFAULT 'tunai' CHECK (bayar IN ('tunai', 'qris', 'transfer')),
    status     TEXT NOT NULL DEFAULT 'baru' CHECK (status IN ('baru', 'diproses', 'diantar', 'selesai', 'batal')),
    pesanan_id BIGINT REFERENCES pesanan(id)
);
CREATE INDEX ix_pesanan_masuk ON pesanan_masuk (toko_id, status, id DESC);
