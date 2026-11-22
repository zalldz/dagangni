// Status aplikasi + antrean offline. Transaksi selalu dicoba kirim langsung; bila gagal karena jaringan,
// disimpan di HP (dengan kunci unik) dan dikirim ulang otomatis. Server menolak dobel lewat kunci itu.
import { api, ambil, simpan, GagalApi, Offline } from './api';

export type Pengguna = { id: number; toko_id: number; nama: string; peran: 'owner' | 'kasir'; kode_toko: string; nama_toko: string };
export type Toko = { nama: string; kode: string; zona: string; pajak_persen: number; diskon_maks: number; alamat: string; footer: string; lebar_struk: number; rekening: string; antar_aktif: boolean; ongkir: number; meja_aktif: boolean; ada_qris: boolean };
export type Shift = { id: number; kasir: string; buka: string; tutup: string | null; modal: number; tunai: number; masuk: number; keluar: number; kas_sistem: number; kas_hitung: number | null; selisih: number | null };
export type Produk = { id: number; nama: string; harga: number; stok: number; kategori: 'Makanan' | 'Minuman'; aktif: boolean; gambar: string | null };

type Antre = { kunci: string; pengguna_id: number; body: Record<string, unknown>; waktu: string; total: number; ringkas: string };
type AntreGagal = Antre & { error: string };

export const app = $state({
	siap: false,
	me: null as null | { pengguna: Pengguna; shift: Shift | null; toko: Toko },
	online: typeof navigator === 'undefined' ? true : navigator.onLine,
	antre: [] as Antre[],
	gagal: [] as AntreGagal[], // ditolak server saat sinkron (mis. stok habis): pemilik perlu tahu
	produk: [] as Produk[]
});

const kProduk = () => `dg_produk_${app.me?.pengguna.toko_id}`;

export async function muatMe() {
	try {
		app.me = await api('me');
		simpan('dg_me', app.me);
		simpan('dg_kode', app.me!.pengguna.kode_toko);
		app.online = true;
	} catch (e) {
		if (e instanceof Offline) {
			app.me = ambil('dg_me', null); // offline: pakai sesi terakhir di HP ini supaya tetap bisa jualan
			app.online = false;
		} else {
			app.me = null;
			localStorage.removeItem('dg_me');
		}
	}
	app.antre = ambil('dg_antre', []);
	app.gagal = ambil('dg_antre_gagal', []);
	if (app.me) app.produk = ambil(kProduk(), []);
	app.siap = true;
}

export async function muatProduk() {
	try {
		const r = await api<{ produk: Produk[] }>('produk');
		app.produk = r.produk;
		simpan(kProduk(), r.produk);
	} catch (e) {
		if (!(e instanceof Offline)) throw e;
		app.online = false;
	}
}

export async function keluar() {
	try {
		await api('logout', {});
	} catch {
		/* offline: hapus sesi lokal saja */
	}
	app.me = null;
	localStorage.removeItem('dg_me');
}

function simpanAntre() {
	simpan('dg_antre', app.antre);
	simpan('dg_antre_gagal', app.gagal);
}

/** Kirim pesanan. Kembali {pesanan} bila diterima server, atau {antre: true} bila disimpan untuk dikirim nanti. */
export async function bayar(body: Record<string, unknown>, total: number, ringkas: string): Promise<{ pesanan?: any; antre?: boolean }> {
	const kunci = crypto.randomUUID();
	try {
		const pesanan = await api('pesanan', { ...body, kunci });
		app.online = true;
		muatProduk().catch(() => {});
		return { pesanan };
	} catch (e) {
		if (!(e instanceof Offline)) throw e;
		app.online = false;
		app.antre.push({ kunci, pengguna_id: app.me!.pengguna.id, body, waktu: new Date().toISOString(), total, ringkas });
		// kurangi stok di HP supaya kasir tidak menjual melebihi stok saat offline
		for (const it of body.items as { id: number; qty: number }[]) {
			const p = app.produk.find((x) => x.id === it.id);
			if (p) p.stok -= it.qty;
		}
		simpan(kProduk(), app.produk);
		simpanAntre();
		return { antre: true };
	}
}

let sedangKirim = false;
/** Kirim antrean milik pengguna yang sedang login (antrean kasir lain menunggu kasir itu login lagi). */
export async function kirimAntre() {
	if (sedangKirim || !app.me) return;
	sedangKirim = true;
	try {
		for (const a of [...app.antre]) {
			if (a.pengguna_id !== app.me.pengguna.id) continue;
			try {
				await api('pesanan', { ...a.body, kunci: a.kunci, waktu: a.waktu });
			} catch (e) {
				if (e instanceof Offline) {
					app.online = false;
					return;
				}
				if (e instanceof GagalApi && e.status === 401) return; // sesi habis: tunggu login, antrean aman
				app.gagal.push({ ...a, error: (e as Error).message });
			}
			app.antre = app.antre.filter((x) => x.kunci !== a.kunci);
			simpanAntre();
		}
		app.online = true;
		await muatProduk();
	} finally {
		sedangKirim = false;
	}
}

export function hapusGagal(kunci: string) {
	app.gagal = app.gagal.filter((x) => x.kunci !== kunci);
	simpanAntre();
}

/** Hitungan di HP (sama dengan server) untuk tampilan; angka resmi tetap dari server. */
export function hitung(subtotal: number, tipe: 'persen' | 'nominal', nilai: number, pajakPersen: number) {
	const diskon = tipe === 'persen' ? Math.round((subtotal * Math.min(Math.max(nilai, 0), 100)) / 100) : Math.min(Math.max(nilai, 0), subtotal);
	const persen = subtotal ? (diskon / subtotal) * 100 : 0;
	const pajak = Math.round(((subtotal - diskon) * pajakPersen) / 100);
	return { diskon, persen, pajak, total: subtotal - diskon + pajak };
}
