# Uji alur lengkap di browser ukuran HP (Playwright + Chromium).
# Pakai: jalankan backend di :8099 dengan DB kosong, lalu: python3 uji/e2e.py <folder-screenshot>
import sys, time
from playwright.sync_api import sync_playwright, expect
OUT = sys.argv[1]; URL = "http://127.0.0.1:8099"
galat = []
with sync_playwright() as p:
    b = p.chromium.launch()
    ctx = b.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2, is_mobile=True, has_touch=True, locale="id-ID")
    pg = ctx.new_page()
    pg.on("console", lambda m: m.type in ("error", "warning") and galat.append(f"{m.type}: {m.text}"))
    pg.on("pageerror", lambda e: galat.append(f"pageerror: {e}"))
    pg.goto(URL); pg.wait_for_selector("text=Buat toko")
    pg.screenshot(path=f"{OUT}/1-daftar.png")
    pg.fill("#toko", "Warung Zalld"); pg.fill("#nama2", "Zalld"); pg.fill("#pinb", "246810"); pg.fill("#pin2", "246810")
    pg.click("text=Buat toko"); pg.wait_for_selector(".kode")
    print("kode toko:", pg.inner_text(".kode"))
    pg.click("text=Mulai jualan"); pg.wait_for_selector("text=Belum ada produk")
    # tambah produk
    pg.click("nav >> text=Kelola"); pg.wait_for_selector("text=＋ Produk")
    for nama, harga, stok in [("Ceker Mercon", "6000", "20"), ("Es Teh", "4000", "3")]:
        pg.click("text=＋ Produk"); pg.fill("#pn", nama); pg.fill("#ph", harga); pg.fill("#ps", stok)
        pg.click("dialog[open] button.utama"); pg.wait_for_selector(f".baris-k >> text={nama}")
    pg.screenshot(path=f"{OUT}/2-kelola.png")
    # jualan tunai
    pg.click("nav >> text=Kasir"); pg.wait_for_selector("button.produk")
    pg.click("button.produk:has-text('Ceker Mercon')"); pg.click("button.produk:has-text('Ceker Mercon')"); pg.click("button.produk:has-text('Es Teh')")
    pg.screenshot(path=f"{OUT}/3-kasir.png")
    pg.click(".bar-bayar button.utama"); pg.wait_for_selector("dialog[open] #terima")
    pg.fill("#terima", "20000"); pg.screenshot(path=f"{OUT}/4-bayar.png")
    pg.click("dialog[open] button:has-text('Selesai')"); pg.wait_for_selector("dialog[open] >> text=Kembalian Rp4.000")
    pg.screenshot(path=f"{OUT}/5-lunas.png")
    pg.click("text=Transaksi baru")
    # jualan saat offline
    ctx.set_offline(True)
    pg.click("button.produk:has-text('Es Teh')"); pg.click(".bar-bayar button.utama")
    pg.click("dialog[open] >> text=QRIS"); pg.click("dialog[open] button:has-text('Selesai')")
    pg.wait_for_selector("dialog[open] >> text=Tersimpan di HP"); pg.screenshot(path=f"{OUT}/6-offline.png")
    pg.click("text=Transaksi baru")
    expect(pg.locator("header .lencana")).to_contain_text("menunggu")
    ctx.set_offline(False); pg.evaluate("dispatchEvent(new Event('online'))")
    expect(pg.locator("header .lencana")).to_have_count(0, timeout=10000)
    pg.click("nav >> text=Riwayat"); pg.wait_for_selector(".baris-o")
    n = pg.locator(".baris-o").count(); print("transaksi di riwayat:", n)
    pg.screenshot(path=f"{OUT}/7-riwayat.png")
    pg.click("nav >> text=Laporan"); pg.wait_for_selector("text=Uang bersih"); pg.screenshot(path=f"{OUT}/8-laporan.png", full_page=True)
    # mode gelap
    pg.emulate_media(color_scheme="dark"); pg.click("nav >> text=Kasir"); pg.wait_for_selector("button.produk"); pg.screenshot(path=f"{OUT}/9-gelap.png")
    # reload saat offline: cangkang dari service worker
    ctx.set_offline(True); pg.reload(); pg.wait_for_selector("button.produk", timeout=10000); print("buka ulang saat offline: OK")
    ctx.set_offline(False)
    pg.emulate_media(color_scheme="light")
    # --- tahap 5: pelanggan pesan dari meja ---
    pg.goto(URL + "/kelola"); pg.click("text=Toko"); pg.wait_for_selector("#tn")
    pg.check("text=Pesan dari meja"); pg.click("form.kartu button.utama"); pg.wait_for_selector("text=Tersimpan ✓")
    pel = b.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2, is_mobile=True, has_touch=True).new_page()
    pel.on("pageerror", lambda e: galat.append(f"pelanggan pageerror: {e}"))
    pel.goto(URL + "/pesan/warung-zalld?meja=2"); pel.wait_for_selector("text=Meja 2")
    pel.click("li:has-text('Ceker Mercon') >> text=Tambah"); pel.click("li:has-text('Ceker Mercon') >> [aria-label='Tambah Ceker Mercon']")
    pel.screenshot(path=f"{OUT}/10-pelanggan-menu.png")
    pel.click(".bar button"); pel.fill("#n", "Andi"); pel.click("text=Kirim pesanan")
    pel.wait_for_selector("text=Terkirim"); pel.screenshot(path=f"{OUT}/11-pelanggan-status.png")
    pg.goto(URL + "/"); pg.wait_for_selector("text=Pesanan masuk (1)", timeout=20000); pg.screenshot(path=f"{OUT}/12-pesanan-masuk.png")
    pg.click(".baris-m"); pg.click("text=Terima & siapkan"); pg.wait_for_selector(".baris-m >> text=Disiapkan")
    pg.click(".baris-m"); pg.click("text=Terima pembayaran di kasir")
    pg.click("dialog[open] >> text=Uang pas"); pg.click("dialog[open] button:has-text('Selesai')")
    pg.wait_for_selector("dialog[open] >> text=Rp12.000"); print("pesanan meja dibayar di kasir: OK")
    pel.reload(); pel.wait_for_selector("li[aria-current='step']:has-text('Selesai')"); print("status pelanggan jadi Selesai: OK")
    b.close()
print("GALAT CONSOLE:", galat if galat else "tidak ada")
