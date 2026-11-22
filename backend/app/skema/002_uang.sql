-- uang manual menempel ke shift pencatatnya: hanya laci orang itu yang berubah
ALTER TABLE kas ADD COLUMN pengguna_id BIGINT REFERENCES pengguna(id);
ALTER TABLE kas ADD COLUMN shift_id BIGINT REFERENCES shift(id);
CREATE INDEX ix_kas_shift ON kas (shift_id);
CREATE INDEX ix_pesanan_shift ON pesanan (shift_id);

-- nama pemilik yang menyetujui diskon kasir di atas batas (NULL = tanpa persetujuan)
ALTER TABLE pesanan ADD COLUMN disetujui TEXT;

ALTER TABLE toko ADD CONSTRAINT ck_toko_zona CHECK (zona IN ('Asia/Jakarta', 'Asia/Makassar', 'Asia/Jayapura'));
ALTER TABLE toko ADD CONSTRAINT ck_toko_persen CHECK (pajak_persen BETWEEN 0 AND 100 AND diskon_maks BETWEEN 0 AND 100);
