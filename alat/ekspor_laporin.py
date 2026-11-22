"""Ekspor data laporin (SQLite) ke JSON untuk diimpor ke Dagangni: `dagangni impor-laporin <file.json> <kode-toko>`.

Pakai: python3 -I alat/ekspor_laporin.py /path/laporin.db > /tmp/laporin.json
File keluaran memuat hash PIN dan data pelanggan: simpan sementara saja (chmod 600) dan hapus setelah impor.
Hanya MEMBACA laporin.db (dibuka read-only), tidak mengubah apa pun.
"""
import base64
import json
import os
import sqlite3
import sys


def baris(c, sql):
    return [dict(r) for r in c.execute(sql)]


def main(db):
    c = sqlite3.connect(f"file:{db}?mode=ro", uri=True)
    c.row_factory = sqlite3.Row
    kolom = lambda t: {r[1] for r in c.execute(f"PRAGMA table_info({t})")}
    folder = os.path.join(os.path.dirname(os.path.abspath(db)), "gambar")
    produk = baris(c, "SELECT * FROM produk")
    for p in produk:  # foto disertakan langsung (base64), nama file tidak dipakai lagi
        f = os.path.join(folder, os.path.basename(p.get("gambar") or ""))
        p["foto"] = base64.b64encode(open(f, "rb").read()).decode() if p.get("gambar") and os.path.isfile(f) else None
        p.setdefault("kategori", "Makanan")
    out = {
        "setting": {r["k"]: r["v"] for r in c.execute("SELECT k, v FROM setting")},
        "kasir": baris(c, "SELECT id, nama, pin_hash, role, aktif FROM kasir"),
        "produk": produk,
        "orders": baris(c, "SELECT * FROM orders"),
        "order_item": baris(c, "SELECT * FROM order_item"),
        "shift": baris(c, "SELECT * FROM shift"),
        "transaksi": baris(c, "SELECT * FROM transaksi WHERE deskripsi NOT LIKE 'POS #%'"),  # baris POS = salinan order
        "pesanan": baris(c, "SELECT * FROM pesanan") if "pesanan" in {r[0] for r in c.execute("SELECT name FROM sqlite_master")} else [],
        "audit": baris(c, "SELECT * FROM audit"),
    }
    assert "kunci" in kolom("orders"), "laporin terlalu lama: jalankan laporin versi terbaru sekali untuk migrasi skema"
    json.dump(out, sys.stdout, ensure_ascii=False)


if __name__ == "__main__":
    main(sys.argv[1])
