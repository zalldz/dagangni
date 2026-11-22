// Cetak struk dari HP: lewat dialog cetak browser, atau aplikasi RawBT (printer termal Bluetooth/LAN di Android).
import { api } from './api';

export async function cetakBrowser(id: number) {
	const { teks } = await api<{ teks: string }>(`pesanan/${id}/struk`);
	let el = document.getElementById('cetak');
	if (!el) {
		el = document.createElement('pre');
		el.id = 'cetak';
		document.body.append(el);
	}
	el.textContent = teks;
	document.body.classList.add('cetak-struk'); // hanya struk yang tercetak (halaman lain seperti QR meja tetap normal)
	addEventListener('afterprint', () => document.body.classList.remove('cetak-struk'), { once: true });
	print();
}

export async function cetakRawBT(id: number) {
	const res = await fetch(`/api/pesanan/${id}/struk.bin`);
	if (!res.ok) throw new Error('Struk gagal diambil');
	const b = new Uint8Array(await res.arrayBuffer());
	let s = '';
	for (const x of b) s += String.fromCharCode(x);
	location.href = 'rawbt:base64,' + btoa(s); // dibuka oleh aplikasi RawBT bila terpasang
}

/** Kecilkan foto sebelum diunggah (hemat kuota & cepat di sinyal lemah). */
export async function kecilkan(file: File, maks = 1200, mutu = 0.85): Promise<string> {
	const bmp = await createImageBitmap(file);
	const k = Math.min(1, maks / Math.max(bmp.width, bmp.height));
	const c = document.createElement('canvas');
	c.width = Math.round(bmp.width * k);
	c.height = Math.round(bmp.height * k);
	c.getContext('2d')!.drawImage(bmp, 0, 0, c.width, c.height);
	return c.toDataURL('image/jpeg', mutu);
}
