-- satu chat Telegram pemilik per toko
CREATE TABLE telegram_chat (
    toko_id   BIGINT PRIMARY KEY REFERENCES toko(id) ON DELETE CASCADE,
    chat_id   BIGINT NOT NULL UNIQUE,
    terhubung TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- kode sekali pakai untuk menghubungkan (dibuat pemilik di aplikasi, dikirim lewat tautan t.me/<bot>?start=<kode>)
CREATE TABLE telegram_kode (
    kode        TEXT PRIMARY KEY,
    toko_id     BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    kedaluwarsa TIMESTAMPTZ NOT NULL
);

-- laporan terjadwal yang sudah terkirim: server restart tidak mengirim dua kali
CREATE TABLE kiriman_terjadwal (
    toko_id BIGINT NOT NULL REFERENCES toko(id) ON DELETE CASCADE,
    jenis   TEXT NOT NULL,
    tanggal DATE NOT NULL,
    PRIMARY KEY (toko_id, jenis, tanggal)
);
