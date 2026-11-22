// Panggilan ke backend. Galat jaringan dibedakan dari galat server supaya kasir bisa lanjut offline.

export class GagalApi extends Error {
	constructor(public status: number, pesan: string) {
		super(pesan);
	}
}
export class Offline extends Error {
	constructor() {
		super('Tidak ada internet');
	}
}

export async function api<T = any>(path: string, body?: unknown): Promise<T> {
	let res: Response;
	try {
		res = await fetch('/api/' + path, body === undefined ? {} : {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(body)
		});
	} catch {
		throw new Offline();
	}
	let data: any = null;
	try {
		data = await res.json();
	} catch {
		/* bukan JSON (mis. halaman galat proxy) */
	}
	if (!res.ok) {
		if (res.status >= 502 && res.status <= 504) throw new Offline(); // server/tunnel tak terjangkau: perlakukan seperti offline
		throw new GagalApi(res.status, data?.error ?? 'Ada gangguan, coba lagi');
	}
	return data as T;
}

export const rp = (n: number) => 'Rp' + Math.round(n).toLocaleString('id-ID');

/** Pesan galat yang bisa ditampilkan ke pengguna. */
export const pesan = (e: unknown) => (e instanceof Error ? e.message : 'Ada gangguan, coba lagi');

export function simpan(k: string, v: unknown) {
	try {
		localStorage.setItem(k, JSON.stringify(v));
	} catch {
		/* penyimpanan penuh / diblokir: aplikasi tetap jalan tanpa cache */
	}
}
export function ambil<T>(k: string, awal: T): T {
	try {
		const v = localStorage.getItem(k);
		return v === null ? awal : (JSON.parse(v) as T);
	} catch {
		return awal;
	}
}

export const jam = (iso: string) => new Date(iso).toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' });
export const tanggalJam = (iso: string) =>
	new Date(iso).toLocaleString('id-ID', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });

/** Angka dari kotak isian rupiah: "25.000" / "25000" → 25000. */
export const angka = (s: string | number) => (typeof s === 'number' ? s : parseInt(String(s).replace(/\D/g, ''), 10) || 0);
